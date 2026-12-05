#!/usr/bin/env bash
# The public demo, locally (`make demo`): builds the dashboard into the server, seeds a fresh
# data/demo.db with the two made-up sites (a year back and a year ahead), and serves it with
# DEMO=1 on http://demo.localhost:8082, which opens the file immutable. Ctrl+C stops it. While
# `make dev` runs, its API counts the demo's page views in "Live demo (local)", as production
# counts demo.analytics.mlz.no.
#
# Runs on the bash 3.2 that macOS ships: no `wait -n`, no associative arrays.
set -euo pipefail
cd "$(dirname "$0")/.."

PORT=8082
URL="http://demo.localhost:$PORT"
HEALTH_URL="http://127.0.0.1:$PORT/healthz"
DEV_API="http://127.0.0.1:8080"
BIN=data/bin/analytics-demo

# ADDR keeps the demo on loopback only. No sign-in of any kind may be set together with DEMO.
export DATABASE_PATH=data/demo.db PUBLIC_URL="$URL" DEMO=1 DEV_LOGIN='' GITHUB_CLIENT_ID='' GITHUB_CLIENT_SECRET=''
export ADDR="127.0.0.1:$PORT"
export TRACKER_SCRIPT_URL="$DEV_API/api/script.js" TRACKER_SITE_ID=devdemosite2 DEMO_URL=''

say() { printf 'demo  %s\n' "$*"; }
die() {
  printf 'demo  %s\n' "$*" >&2
  exit 1
}

for tool in go bun curl; do
  command -v "$tool" >/dev/null || die "$tool not found. Run \`mise install\` (versions are pinned in mise.toml)."
done
if (: </dev/tcp/127.0.0.1/"$PORT") 2>/dev/null; then
  die "port $PORT is already in use. Stop what holds it, or an earlier make demo."
fi

say "building the dashboard into the server ($BIN)"
make --no-print-directory embed-web >/dev/null
mkdir -p "$(dirname "$BIN")"
go build -o "$BIN" ./apps/server/cmd/analytics

say "seeding a fresh $DATABASE_PATH (about half a minute)"
rm -f "$DATABASE_PATH" "$DATABASE_PATH-wal" "$DATABASE_PATH-shm"
"$BIN" seed -public | sed "s/^/      /"

server=''
cleanup() {
  trap - EXIT INT TERM
  if [ -n "$server" ]; then
    kill -TERM "$server" 2>/dev/null || true
  fi
  wait 2>/dev/null || true
  say "stopped"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

"$BIN" serve </dev/null &
server=$!

tries=0
until curl -fsS -o /dev/null "$HEALTH_URL" 2>/dev/null; do
  kill -0 "$server" 2>/dev/null || die "the server exited; its output is above."
  tries=$((tries + 1))
  [ "$tries" -le 60 ] || die "$URL did not answer within 30 seconds."
  sleep 0.5
done

say "ready: $URL (read-only, no sign-in). Ctrl+C stops it."
if ! curl -fsS -o /dev/null "$DEV_API/healthz" 2>/dev/null; then
  say "make dev is not running, so page views are not counted (start it for \"Live demo (local)\")."
fi
wait "$server" || die "the server exited; its output is above."
