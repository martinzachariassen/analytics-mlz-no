#!/usr/bin/env bash
# Verifies the public demo's image: it starts on a read-only file system with the database seeded
# during the build, serves both sites without sign-in, refuses every write, and shows traffic up
# to now and none after it.
#
#   make docker-demo && deploy/docker/test-demo.sh            # uses analytics-mlz-no:demo
#
# Needs docker, curl and jq. Removes the container when it exits.
set -euo pipefail

IMAGE=${IMAGE:-analytics-mlz-no:demo}
PORT=${PORT:-18082}
name=analytics-demo-test
base="http://127.0.0.1:$PORT"

cleanup() { docker rm -f "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup

fail() {
  echo "FAIL: $*" >&2
  docker logs "$name" >&2 || true
  exit 1
}

# --read-only and no volume: the demo must not need to write anywhere.
docker run -d --name "$name" --read-only -p "127.0.0.1:$PORT:8080" \
  -e PUBLIC_URL="$base" "$IMAGE" >/dev/null
for _ in $(seq 1 50); do
  curl -fsS "$base/healthz" >/dev/null 2>&1 && break
  sleep 0.2
done
curl -fsS "$base/healthz" >/dev/null || fail "the demo did not start"

me=$(curl -fsS "$base/api/auth/me")
[ "$(jq -r .demo <<<"$me")" = true ] || fail "/api/auth/me is not the demo user: $me"

sites=$(curl -fsS "$base/api/sites")
for id in fjordwriting coffeeroasts; do
  jq -e --arg id "$id" 'any(.[]; .id == $id)' <<<"$sites" >/dev/null || fail "site $id missing: $sites"
done

# The data runs up to now: today has page views, and no site's last event lies ahead.
today=$(curl -fsS "$base/api/sites/coffeeroasts/stats")
[ "$(jq '.summary.pageviews' <<<"$today")" -gt 0 ] || fail "no page views today: $today"
now=$(date -u +%s)
jq -e --argjson now "$now" 'all(.[]; (.last_event_at | sub("\\.[0-9]+"; "") | fromdateiso8601) <= $now)' \
  <<<"$sites" >/dev/null || fail "a last event lies in the future: $sites"

status=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' \
  -H "Origin: $base" -d '{"name":"x","domain":"x.example"}' "$base/api/sites")
[ "$status" = 403 ] || fail "POST /api/sites answered $status, want 403"

echo "ok: the demo image serves a read-only, current demo"
