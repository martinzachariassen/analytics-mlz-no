#!/bin/sh
# Writes a standalone, gzipped copy of the database to a separate bucket.
#
#   backup.sh [prefix]     prefix is a folder in the bucket (default: hourly)
#
# It restores the latest state from the Litestream replica (LITESTREAM_REPLICA_URL), so it never
# touches the running server or its database. This is a second line of defence: if the replica
# itself were damaged or deleted, these files still restore with a plain `gunzip`.
#
# Every restored copy must pass `analytics db check` (SQLite's quick_check plus the schema)
# before it is uploaded, so a damaged database fails the job instead of becoming a backup. Its
# visitor salts are then removed (`analytics db strip-salts`): backups are kept for months, and
# with a day's salt anyone holding one could recompute that day's visitor ids.
#
# Uploads to BACKUP_BUCKET with the service account of the Cloud Run Job (metadata server).
# With OFFSITE_BACKUP_BUCKET set, daily backups also go to that bucket, which lives in another
# project and region (deploy/gcp/terraform/main/offsite.tf). For tests, set BACKUP_DEST_DIR (and
# OFFSITE_BACKUP_DEST_DIR) to write to local folders instead.
#
# An empty replica normally means "nothing to back up yet" and exits 0. With
# BACKUP_EXPECT_DATA=1 it is an error: once a service has data, an empty replica means it was
# lost, and a backup run that succeeds anyway would hide that.
set -eu

prefix=${1:-hourly}
: "${LITESTREAM_REPLICA_URL:?LITESTREAM_REPLICA_URL is required}"

# Reads an on/off setting. A value that is neither stops the script, so a typo cannot quietly turn
# a safety check off.
is_on() {
  case "$2" in
    1 | true) return 0 ;;
    0 | false) return 1 ;;
  esac
  echo "$1 must be 1, true, 0 or false, got \"$2\"" >&2
  exit 1
}

expect_data=0
if is_on BACKUP_EXPECT_DATA "${BACKUP_EXPECT_DATA:-0}"; then
  expect_data=1
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Exits 0 without writing a file when the replica has no backups yet.
litestream restore -if-replica-exists -o "$tmp/analytics.db" "$LITESTREAM_REPLICA_URL"
if [ ! -s "$tmp/analytics.db" ]; then
  if [ "$expect_data" = "1" ]; then
    echo "backup: the replica is empty but BACKUP_EXPECT_DATA=1; the database may have been lost" >&2
    exit 1
  fi
  echo "backup: no data in the replica yet, nothing to back up"
  exit 0
fi

# A restored file that is not a sound database must never replace a good backup.
if [ "$(head -c 15 "$tmp/analytics.db")" != "SQLite format 3" ]; then
  echo "backup: restored file is not a SQLite database" >&2
  exit 1
fi
if ! analytics db check -path "$tmp/analytics.db"; then
  echo "backup: restored database failed the integrity check" >&2
  exit 1
fi
if ! analytics db strip-salts -path "$tmp/analytics.db"; then
  echo "backup: could not remove the visitor salts" >&2
  exit 1
fi

# Seconds plus the Cloud Run execution id keep retries from colliding with a partial earlier
# upload: the job may only create objects, never overwrite them.
name="$prefix/$(date -u +%Y-%m-%dT%H%M%SZ)${CLOUD_RUN_EXECUTION:+-${CLOUD_RUN_EXECUTION##*-}}.db.gz"
gzip -c "$tmp/analytics.db" > "$tmp/backup.db.gz"
size=$(wc -c < "$tmp/backup.db.gz")

# upload BUCKET DIR: copies the backup to DIR when it is set (tests), otherwise to BUCKET.
upload() {
  if [ -n "$2" ]; then
    mkdir -p "$2/$prefix"
    cp "$tmp/backup.db.gz" "$2/$name"
    return
  fi
  if [ -z "${token:-}" ]; then
    token=$(curl -fsS --retry 3 --retry-all-errors -H "Metadata-Flavor: Google" \
      "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token" |
      sed -n 's/.*"access_token" *: *"\([^"]*\)".*/\1/p')
    if [ -z "$token" ]; then
      echo "backup: could not get an access token" >&2
      exit 1
    fi
  fi
  encoded=$(printf '%s' "$name" | sed 's#/#%2F#g')
  curl -fsS --retry 3 --retry-all-errors -X POST \
    -H "Authorization: Bearer $token" \
    -H "Content-Type: application/gzip" \
    --data-binary "@$tmp/backup.db.gz" \
    "https://storage.googleapis.com/upload/storage/v1/b/$1/o?uploadType=media&name=$encoded" >/dev/null
}

if [ -z "${BACKUP_DEST_DIR:-}" ]; then
  : "${BACKUP_BUCKET:?BACKUP_BUCKET is required}"
fi
upload "${BACKUP_BUCKET:-}" "${BACKUP_DEST_DIR:-}"
echo "backup: wrote $name ($size bytes)"

# Only the daily file goes off-site: one copy a day is enough to survive losing this project.
if [ "$prefix" = "daily" ] && { [ -n "${OFFSITE_BACKUP_BUCKET:-}" ] || [ -n "${OFFSITE_BACKUP_DEST_DIR:-}" ]; }; then
  upload "${OFFSITE_BACKUP_BUCKET:-}" "${OFFSITE_BACKUP_DEST_DIR:-}"
  echo "backup: wrote $name off-site"
fi
