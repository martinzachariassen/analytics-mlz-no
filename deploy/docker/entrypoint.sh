#!/bin/sh
# Runs the server. When LITESTREAM_REPLICA_URL is set (e.g. gs://bucket/analytics), the database
# is restored from the replica if missing and then continuously replicated while the server runs.
# With REQUIRE_REPLICA=1 a missing database AND an empty replica is an error instead of a fresh
# start: a production instance must never quietly begin with no data. With Litestream running,
# the server gets LITESTREAM_SOCKET (the socket in litestream.yml) and waits for each stored event
# to reach the replica. With REPLICA_LEASE=1 (gs:// replicas only) the instance first waits for
# the replica lease, so it never restores or writes while another instance still writes the
# replica, as during a deploy; see apps/server/internal/lease. Admin subcommands (e.g.
# `sites list`) run directly, with any further arguments.
set -eu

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

require_replica=0
if is_on REQUIRE_REPLICA "${REQUIRE_REPLICA:-0}"; then
  require_replica=1
fi

replica_lease=0
if is_on REPLICA_LEASE "${REPLICA_LEASE:-0}"; then
  replica_lease=1
fi

# Takes the replica lease, then restores the database while holding it. `analytics serve`, started
# by Litestream below, adopts the lease through the same REPLICA_LEASE_OWNER.
restore_with_lease() {
  REPLICA_LEASE_OWNER=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
  export REPLICA_LEASE_OWNER
  if [ "$require_replica" = "1" ]; then
    analytics lease acquire -- litestream restore -if-db-not-exists -o "$DATABASE_PATH" "$LITESTREAM_REPLICA_URL"
  else
    analytics lease acquire -- litestream restore -if-db-not-exists -if-replica-exists -o "$DATABASE_PATH" "$LITESTREAM_REPLICA_URL"
  fi
}

if [ "$#" -eq 0 ] || [ "$1" = "serve" ]; then
  if [ "$require_replica" = "1" ] && [ -z "${LITESTREAM_REPLICA_URL:-}" ]; then
    echo "REQUIRE_REPLICA=1 needs LITESTREAM_REPLICA_URL: refusing to start without a replica" >&2
    exit 1
  fi
  if [ "$replica_lease" = "1" ] && [ -z "${LITESTREAM_REPLICA_URL:-}" ]; then
    echo "REPLICA_LEASE=1 needs LITESTREAM_REPLICA_URL" >&2
    exit 1
  fi
  if [ -n "${LITESTREAM_REPLICA_URL:-}" ]; then
    if [ "$replica_lease" = "1" ]; then
      restore_with_lease
    elif [ "$require_replica" = "1" ] && [ ! -f "$DATABASE_PATH" ]; then
      # Fails when the replica has no backup; litestream prints why.
      litestream restore -o "$DATABASE_PATH" "$LITESTREAM_REPLICA_URL"
    fi
    export LITESTREAM_SOCKET=/tmp/litestream.sock
    exec litestream replicate -config /etc/litestream.yml -restore-if-db-not-exists -exec "analytics serve"
  fi
  exec analytics serve
fi

exec analytics "$@"
