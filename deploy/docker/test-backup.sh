#!/usr/bin/env bash
# Verifies the standalone backup (backup.sh): writes events, kills the server without a chance to
# shut down (so only what the server waited for is in the replica), runs the backup script
# against that replica and checks that the gzipped files it produces, including the off-site copy
# of the daily one, are databases with every event.
#
#   make docker && deploy/docker/test-backup.sh
#
# Needs docker, curl, gunzip and sqlite3. Temporary docker volumes are removed on exit.
set -euo pipefail

IMAGE=${IMAGE:-analytics-mlz-no:local}
PORT=${PORT:-18081}
EVENTS=${EVENTS:-20}
name=analytics-backup-test
data=$name-data
replica=$name-replica
out=$name-out
offsite=$name-offsite
work=$(mktemp -d)
cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm "$data" "$replica" "$out" "$offsite" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

docker volume create "$data" >/dev/null
docker volume create "$replica" >/dev/null
docker volume create "$out" >/dev/null
docker volume create "$offsite" >/dev/null
docker run --rm --user root -v "$replica:/replica" -v "$out:/out" -v "$offsite:/offsite" \
  --entrypoint chown "$IMAGE" 10001 /replica /out /offsite

run_backup() {
  docker run --rm -v "$replica:/replica" -v "$out:/out" -v "$offsite:/offsite" \
    -e LITESTREAM_REPLICA_URL=file:///replica -e BACKUP_DEST_DIR=/out -e OFFSITE_BACKUP_DEST_DIR=/offsite \
    --entrypoint /usr/local/bin/backup.sh "$IMAGE" "$@"
}

echo "==> backup of an empty replica must succeed without writing a file"
run_backup hourly
if [ -n "$(docker run --rm -v "$out:/out" --entrypoint sh "$IMAGE" -c 'ls -A /out')" ]; then
  echo "FAIL: a file was written for an empty replica" >&2
  exit 1
fi

echo "==> with BACKUP_EXPECT_DATA=1 an empty replica must fail"
if docker run --rm -v "$replica:/replica" -v "$out:/out" \
    -e LITESTREAM_REPLICA_URL=file:///replica -e BACKUP_DEST_DIR=/out -e BACKUP_EXPECT_DATA=1 \
    --entrypoint /usr/local/bin/backup.sh "$IMAGE" hourly >/dev/null 2>&1; then
  echo "FAIL: backup.sh succeeded on an empty replica with BACKUP_EXPECT_DATA=1" >&2
  exit 1
fi

echo "==> starting the server and sending $EVENTS events"
docker run -d --name "$name" -p "127.0.0.1:$PORT:8080" \
  -v "$data:/data" -v "$replica:/replica" \
  -e LITESTREAM_REPLICA_URL=file:///replica "$IMAGE" >/dev/null
up=0
for _ in $(seq 1 100); do
  curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1 && up=1 && break
  sleep 0.2
done
if [ "$up" != 1 ]; then
  echo "FAIL: server did not become healthy" >&2
  docker logs "$name" >&2
  exit 1
fi
site=$(docker exec "$name" analytics sites add -domain example.com | sed -n 's/^Site ID: //p')
# A site row is written outside POST /api/event, so give Litestream's interval time for it.
# The events get no such grace: SIGKILL leaves no final sync, so they are in the replica only
# because each request waited for it.
sleep 2
for i in $(seq 1 "$EVENTS"); do
  curl -fsS -A "Mozilla/5.0 (X11; Linux x86_64) Firefox/130.0" -H "Origin: https://example.com" \
    --data "{\"site\":\"$site\",\"url\":\"https://example.com/page-$i\"}" \
    "http://127.0.0.1:$PORT/api/event" >/dev/null
done
docker kill -s KILL "$name" >/dev/null

echo "==> running backup.sh (BACKUP_EXPECT_DATA=1 passes now that there is data)"
run_backup hourly
docker run --rm -v "$replica:/replica" -v "$out:/out" -v "$offsite:/offsite" \
  -e LITESTREAM_REPLICA_URL=file:///replica -e BACKUP_DEST_DIR=/out -e OFFSITE_BACKUP_DEST_DIR=/offsite \
  -e BACKUP_EXPECT_DATA=1 -e CLOUD_RUN_EXECUTION=analytics-backup-abc12 \
  --entrypoint /usr/local/bin/backup.sh "$IMAGE" daily
if ! docker run --rm -v "$out:/out" --entrypoint sh "$IMAGE" -c 'ls /out/daily/*-abc12.db.gz' >/dev/null; then
  echo "FAIL: the execution id is not part of the file name" >&2
  exit 1
fi

echo "==> only the daily backup goes off-site"
if docker run --rm -v "$offsite:/offsite" --entrypoint sh "$IMAGE" -c 'ls /offsite/hourly' >/dev/null 2>&1; then
  echo "FAIL: an hourly backup was written off-site" >&2
  exit 1
fi

for copy in out/hourly out/daily offsite/daily; do
  vol=$out
  [ "${copy%%/*}" = offsite ] && vol=$offsite
  file=$(docker run --rm -v "$vol:/${copy%%/*}" --entrypoint sh "$IMAGE" -c "ls /$copy/*.db.gz")
  rm -rf "$work/o" && mkdir "$work/o"
  docker run --rm -v "$vol:/${copy%%/*}" --entrypoint cat "$IMAGE" "$file" | gunzip > "$work/o/backup.db"
  count=$(sqlite3 "$work/o/backup.db" 'SELECT count(*) FROM events')
  echo "    $copy: $file has $count events"
  if [ "$count" -ne "$EVENTS" ]; then
    echo "FAIL: expected $EVENTS events in $copy, got $count" >&2
    exit 1
  fi
  salts=$(sqlite3 "$work/o/backup.db" 'SELECT count(*) FROM salts')
  if [ "$salts" -ne 0 ]; then
    echo "FAIL: $copy still holds $salts visitor salt(s)" >&2
    exit 1
  fi
done

echo "==> the replica holds today's salt, so the backups above really removed it"
docker run --rm -v "$replica:/replica" --entrypoint sh "$IMAGE" -c '
  litestream restore -o /tmp/r.db file:///replica >/dev/null 2>&1 && cat /tmp/r.db' > "$work/o/replica.db"
salts=$(sqlite3 "$work/o/replica.db" 'SELECT count(*) FROM salts')
if [ "$salts" -ne 1 ]; then
  echo "FAIL: expected 1 salt in the replica, got $salts; the check above proves nothing" >&2
  exit 1
fi

echo "==> a damaged database must fail the check backup.sh runs before uploading"
docker run --rm -v "$replica:/replica" --entrypoint sh "$IMAGE" -c '
  litestream restore -o /tmp/a.db file:///replica >/dev/null 2>&1
  size=$(wc -c < /tmp/a.db)
  # Overwrite everything after the first page with 0xff.
  dd if=/dev/zero bs=4096 count=$((size / 4096 - 1)) 2>/dev/null | tr "\000" "\377" |
    dd of=/tmp/a.db bs=4096 seek=1 conv=notrunc 2>/dev/null
  ! analytics db check -path /tmp/a.db >/dev/null 2>&1' ||
  { echo "FAIL: analytics db check passed a damaged database" >&2; exit 1; }

echo "OK: every backup, off-site copy included, has all $EVENTS events, sent right before a SIGKILL, and no salt"
