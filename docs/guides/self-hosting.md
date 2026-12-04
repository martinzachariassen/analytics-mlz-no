# Self-hosting

> **TL;DR** — Start the server with
> `docker compose -f deploy/docker/docker-compose.yml up -d --build`, add a site with
> `analytics sites add -domain example.com`, and put the script tag on your pages. Data lives in
> a single SQLite file.

**Read this if:** you want to run the server on your own machine or VM. To deploy to Google
Cloud, see [deploy-gcp.md](deploy-gcp.md).

The image and the release binaries contain everything: the API, event collection, the tracking
script and the dashboard. Open `PUBLIC_URL` in a browser to sign in. The server sends the
dashboard with the same security headers (Content-Security-Policy included) and caching that
production gets from Firebase Hosting, so a reverse proxy only needs to add TLS.

<details>
<summary>Serving the dashboard from somewhere else</summary>

The dashboard must be served from the **same origin** as `/api`, or the session cookie and the
CSRF check fail. To put it on a CDN, as production does with Firebase Hosting, serve
`apps/web/dist` (`make web`) with the headers and rewrites in `apps/web/firebase.json` and send
`/api/*` to the server. Requests for files never reach the server then; the embedded copy just
goes unused. A binary built from source with plain `go build` (or `make run`) has no dashboard
and says so at startup; `make build` embeds it.

</details>

## 1. Install

| Option | How |
|---|---|
| **Docker image** (linux/amd64, linux/arm64) | `docker pull ghcr.io/martinzachariassen/analytics-mlz-no:latest`, or pin a version such as `:0.1.0` |
| **Static binary** (Linux and macOS, amd64 and arm64) | From the [releases page](https://github.com/martinzachariassen/analytics-mlz-no/releases), dashboard included. Verify it with `checksums.txt`. The binary has no GeoIP database: set `GEOIP_DB_PATH` to a DB-IP Lite country `.mmdb` file to record countries |
| **From source** | `make build` for `bin/analytics` with the dashboard (needs Bun), or `make dev` for a local test environment (see [CONTRIBUTING.md](../../.github/CONTRIBUTING.md)) |

## 2. Start it and add a site

```sh
cp deploy/docker/.env.example deploy/docker/.env   # then edit it
docker compose -f deploy/docker/docker-compose.yml up -d --build
docker compose -f deploy/docker/docker-compose.yml exec analytics analytics sites add -domain example.com
```

`deploy/docker/.env` (git-ignored) holds the settings; every variable is in
[configuration.md](../reference/configuration.md). `sites add` prints the site id. To run a
published release instead of building from source:

```sh
ANALYTICS_IMAGE=ghcr.io/martinzachariassen/analytics-mlz-no:0.1.0 \
  docker compose -f deploy/docker/docker-compose.yml up -d --no-build
```

Verify a published image's provenance before you run it:

```sh
gh attestation verify oci://ghcr.io/martinzachariassen/analytics-mlz-no:0.1.0 --owner martinzachariassen
```

The compose file is hardened by default:

- The port binds to `127.0.0.1:8080` only. Put a reverse proxy with TLS in front (see
  [below](#4-behind-a-reverse-proxy)).
- The container runs read-only as an unprivileged user, with all capabilities dropped and
  `no-new-privileges`. `/data` is the only writable volume (plus a `/tmp` tmpfs).
- It is limited to 1 CPU and 512 MB of memory, rotates its logs (3 × 10 MB), and has a healthcheck
  on `/healthz`.

Send a test event:

```sh
curl -A "Mozilla/5.0" -H "Origin: https://example.com" \
  --data '{"site":"<site-id>","url":"https://example.com/"}' http://localhost:8080/api/event
```

A `202` means the event was accepted. Then add the script to your site; see
[tracking.md](tracking.md).

## 3. Dashboard sign-in (GitHub)

1. Create an OAuth App at <https://github.com/settings/developers>.
   - Homepage URL: your `PUBLIC_URL`
   - Authorization callback URL: `<PUBLIC_URL>/api/auth/github/callback`
2. Find your numeric GitHub account id: `curl -s https://api.github.com/users/<username>`
   (the `id` field).
3. Set `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` and `ALLOWED_GITHUB_USERS` (comma-separated,
   each `username:id`, for example `octocat:583231`) in `deploy/docker/.env`, or in your
   environment.

There are no passwords. The first sign-in of an account only works when its entry names the
account id, so a username that is free or has been released cannot be claimed by someone else
just by registering it. After that first sign-in the username is bound to the id, and an entry
with only the username is enough. Still, keep the id in the entry: it is what the server then
checks on every request.

- `PUBLIC_URL` must be an origin (`https://analytics.example.com`, no path) and `https://` when
  sign-in is enabled. `http://localhost` is the exception.
- Sessions last 7 days without use and are extended while in use, for at most 30 days.
- Removing a username from `ALLOWED_GITHUB_USERS` signs that user out at their next request.
  `analytics sessions revoke [-user LOGIN]` does it immediately; see
  [cli.md](../reference/cli.md#sessions-revoke).

## 4. Behind a reverse proxy

The compose file only listens on localhost, so a reverse proxy is how the server is reached from
outside. Set `PROXY_HOPS=1` in `deploy/docker/.env` when nginx, Caddy or Traefik sits in front of
the server. Otherwise every visitor looks like the proxy. See [configuration.md](../reference/configuration.md#proxy_hops).

## 5. Backups

- Set `LITESTREAM_REPLICA_URL` (for example `s3://bucket/analytics` or `gs://bucket/analytics`)
  for continuous replication. The image restores from the replica on start when the database
  file is missing. S3 and GCS credentials are listed in
  [configuration.md](../reference/configuration.md#environment-variables). With a replica set,
  the server answers each event only once it is in the replica (`LITESTREAM_SOCKET`, set by the
  image), so a crash cannot lose accepted events.
- Set `REQUIRE_REPLICA=1` once the replica holds data. A missing database with an empty replica
  then stops the container instead of starting it empty.
- Without Litestream, use `sqlite3 analytics.db ".backup backup.db"`. Copying the file of a
  running server can give an inconsistent copy, because the database runs in WAL mode.
- Check a backup before you rely on it: `analytics db check -path backup.db` (see the
  [CLI reference](../reference/cli.md#db-check)).
- `deploy/docker/test-restore.sh` checks backup and restore against the local image, and
  `deploy/docker/test-backup.sh` checks the standalone backup script (`backup.sh`), including
  that every accepted event is in the replica even when the container is killed.

## Next steps

- [Tracking your site](tracking.md)
- [All configuration options](../reference/configuration.md)
- [Upgrading](upgrading.md) · [Runbook](../operations/runbook.md)
