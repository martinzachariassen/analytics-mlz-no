# Self-hosting

This page takes you from nothing to your own analytics server, running on a machine you control
with Docker. It is for anyone who can follow shell commands on a Linux server; you do not need to
know Go or React. At the end you have a dashboard behind HTTPS, your first site counting page
views, and a backup you have tested. The Google Cloud setup behind mlz.no is
[the reference deployment](../deploy/gcp/README.md); this page covers any server with Docker.

On this page:

- [What you need](#what-you-need)
- [How the pieces fit](#how-the-pieces-fit)
- [Run it with Docker Compose](#run-it-with-docker-compose)
- [Put it behind HTTPS](#put-it-behind-https)
- [Create a GitHub OAuth app](#create-a-github-oauth-app)
- [Sign in and add your first site](#sign-in-and-add-your-first-site)
- [Country lookup](#country-lookup)
- [Backups and restore](#backups-and-restore)
- [Upgrading](#upgrading)
- [Move to another server](#move-to-another-server)
- [Uninstall](#uninstall)
- [Run the binary without Docker](#run-the-binary-without-docker)
- [Troubleshooting](#troubleshooting)

## What you need

| You need | Why |
|---|---|
| A Linux server with Docker and Docker Compose 2.24 or later | The compose file uses the optional `env_file` form, which older Compose versions reject. |
| 1 CPU and 512 MB of memory | The compose file limits the container to this. It is plenty for personal sites. |
| A domain name pointing at the server, such as `analytics.example.com` | Sign-in needs HTTPS, and HTTPS needs a name. |
| A GitHub account | The dashboard has no passwords; you sign in with GitHub. |
| A bucket in S3, an S3-compatible store or Google Cloud Storage (recommended) | Litestream copies the database there every second, so losing the server does not lose your data. |

## How the pieces fit

The container runs two programs: [Litestream](https://litestream.io), which starts the
`analytics` server and copies its database to object storage, and the server itself, which
serves the tracking script, collects events and serves the dashboard. Everything the server
knows lives in one SQLite file on a Docker volume.

```mermaid
flowchart LR
  subgraph C["Docker container"]
    L["Litestream"] -->|starts| A["analytics serve"]
  end
  B["Browser: visitor or you"] -->|HTTPS| P["Reverse proxy (Caddy)"]
  P -->|"127.0.0.1:8080"| A
  A -->|writes| D["analytics.db on the /data volume"]
  L -->|reads changes| D
  L -->|"uploads every second"| R["Replica in object storage"]
```

With a bucket, the server waits up to two seconds for Litestream to upload an event before it answers,
so an accepted event survives losing the server. Without one, Litestream does not run and the volume
holds the only copy. [How it works](how-it-works.md#durability) explains why.

## Run it with Docker Compose

Clone the release on the server and copy the example settings:

```sh
git clone --branch v1.1.0 https://github.com/martinzachariassen/analytics-mlz-no.git
cd analytics-mlz-no
cp deploy/docker/.env.example deploy/docker/.env
```

Edit `deploy/docker/.env`. A self-hoster sets these; [configuration](reference/configuration.md)
lists every other variable and its default.

| Variable | Set it to |
|---|---|
| `ANALYTICS_IMAGE` | The published image: remove the `#` in front of it. |
| `PUBLIC_URL` | The address you open the dashboard on, such as `https://analytics.example.com`. An origin only: no path, no trailing slash. |
| `PROXY_HOPS` | `1` behind one reverse proxy, which the next section sets up. See [Put it behind HTTPS](#put-it-behind-https). |
| `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | From [the OAuth app](#create-a-github-oauth-app). Leave them empty until then. |
| `ALLOWED_GITHUB_USERS` | Who may sign in, as `username:id`, comma-separated. |
| `LITESTREAM_REPLICA_URL` | Where the replica goes. See [Backups and restore](#backups-and-restore). |

Download the image and start it:

```sh
docker compose -f deploy/docker/docker-compose.yml pull
docker compose -f deploy/docker/docker-compose.yml up -d --no-build
docker compose -f deploy/docker/docker-compose.yml logs -f analytics
```

A healthy start logs `listening`. Check it from the server:

```sh
curl http://127.0.0.1:8080/healthz
```

`{"status":"ok"}` means the server can reach its database.

The compose file is locked down on purpose: the port listens on `127.0.0.1` only, so nothing
reaches the server except through your proxy. The container runs as an unprivileged user with a
read-only file system and no Linux capabilities; `/data` is the only place it can write. Logs
rotate at 3 × 10 MB.

**The image.** Each release publishes one for amd64 and arm64 to
`ghcr.io/martinzachariassen/analytics-mlz-no`, tagged with the version (`1.1.0`), the minor version
(`1.1`), the major version (`1`) and `latest`. Pin the full version, so a restart never upgrades you
by surprise. To check that GitHub built it from this repository:

```sh
gh attestation verify oci://ghcr.io/martinzachariassen/analytics-mlz-no:1.1.0 --owner martinzachariassen
```

**Build it yourself.** Leave `ANALYTICS_IMAGE` out of `.env` and build from your clone. `VERSION` is
what `analytics version` prints. The build downloads the DB-IP country database, so it needs internet
access:

```sh
VERSION=$(git describe --tags) docker compose -f deploy/docker/docker-compose.yml up -d --build
```

## Put it behind HTTPS

The server speaks plain HTTP on `127.0.0.1:8080`. A reverse proxy on the same machine adds HTTPS.
[Caddy](https://caddyserver.com) gets and renews the certificate by itself; this is the whole
`Caddyfile`:

```text
analytics.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

nginx and Traefik work too; they need to forward `X-Forwarded-For`.

Then set `PROXY_HOPS` in `.env` to the number of proxies in front of the server, `1` for Caddy alone,
and apply it:

```sh
docker compose -f deploy/docker/docker-compose.yml up -d
```

The server needs the visitor's real IP address for three things: the per-visitor hash, the country,
and the rate limits that stop one client from flooding it. Behind a proxy, the TCP connection
comes from the proxy, and the visitor's address is in `X-Forwarded-For`. `PROXY_HOPS` tells the
server which entry of that header to trust, counted from the right
([`httpx.ClientIP`](../apps/server/internal/httpx/httpx.go)).

- **Too low** (`0` behind a proxy): every visitor looks like the proxy. You see one visitor and
  one country, and all traffic shares one client's rate limit, so real events get `429`.
- **Too high**: the server reads an entry the visitor wrote, so anyone can pick a fake address,
  dodge the per-client limit and inflate your visitor count.

The same happens when the server can also be reached without one of the proxies: a request
that skips a proxy has one hop fewer, so the entry the server trusts is one the client wrote.
Keep the server reachable only through the proxies you counted (in Docker, publish the port on
`127.0.0.1`, as the compose file does). A limit on the connection's own address still applies,
so the damage is made-up visitors, not an outage.

If you put a CDN in front of the proxy, count it as well, and configure the proxy to keep the
CDN's `X-Forwarded-For` (in Caddy, `trusted_proxies`). By default Caddy replaces the header with
the address it saw, which is what you want with no CDN.

## Create a GitHub OAuth app

The dashboard signs you in with GitHub and asks for no permissions: it reads only your public
username and account id.

1. Open <https://github.com/settings/developers> and choose **New OAuth App**.
2. Set **Homepage URL** to your `PUBLIC_URL`.
3. Set **Authorization callback URL** to `PUBLIC_URL` followed by `/api/auth/github/callback`,
   for example `https://analytics.example.com/api/auth/github/callback`.
4. Create the app, generate a client secret, and put both values in `deploy/docker/.env`.
5. Find your numeric account id: `curl -s https://api.github.com/users/<username>` and read the
   `id` field.
6. Set `ALLOWED_GITHUB_USERS=<username>:<id>`, for example `octocat:583231`.
7. Restart: `docker compose -f deploy/docker/docker-compose.yml up -d`.

Why the id: a GitHub username can be renamed and then registered by someone else, an id cannot.
The first sign-in of an account only works when its entry names the id, and so does the first
sign-in after the account is renamed at GitHub. The server checks the
format when it starts, and the start log shows the callback URL it expects.

Once sign-in is on, `PUBLIC_URL` must start with `https://` (only `http://localhost` is exempt),
because the session cookie would otherwise travel unencrypted.

## Sign in and add your first site

Open `PUBLIC_URL` (or `PUBLIC_URL/login`, which is always the sign-in page), choose **Sign in
with GitHub**, and approve. In the dashboard, choose
**Add site**, enter the domain (`example.com`; subdomains are counted too) and an optional name.
The dashboard opens the new site and shows its tracking snippet under **Settings → Tracking
code**.

From the command line, without signing in:

```sh
docker compose -f deploy/docker/docker-compose.yml exec analytics \
  analytics sites add -domain example.com -name "My blog"
docker compose -f deploy/docker/docker-compose.yml exec analytics analytics sites list
```

`sites add` prints the site id. Put the script tag on your pages as [tracking](tracking.md#add-the-script)
describes, then visit one. The site shows "Waiting for the first event…" until the first page
view arrives. Every command and flag is in the [CLI reference](reference/cli.md).

## Country lookup

The server turns each visitor's IP address into a two-letter country code, stores only the code,
and forgets the address ([privacy](privacy.md)). It reads a MaxMind-format database file from
`GEOIP_DB_PATH` ([`internal/geo`](../apps/server/internal/geo/geo.go)).

The Docker image already contains the free
[DB-IP Lite Country](https://db-ip.com/db/download/ip-to-country-lite) database and sets
`GEOIP_DB_PATH` for you; `/usr/share/geoip/VERSION` inside the container names its month. DB-IP
publishes a new file each month; rebuild or pull a newer image to pick it up.

To use another file, such as a newer DB-IP month or MaxMind's GeoLite2 Country (free with a
MaxMind account), add a read-only mount to `volumes:` in the compose file and set
`GEOIP_DB_PATH=/geoip/country.mmdb` in `.env`:

```yaml
    volumes:
      - analytics-data:/data
      - /srv/geoip/dbip-country-lite.mmdb:/geoip/country.mmdb:ro
```

DB-IP Lite is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/): if you
show its results publicly, credit DB-IP. Without a file, the server logs
`GEOIP_DB_PATH not set; country will not be recorded` and every visitor's country is unknown.

## Backups and restore

### What is replicated

Set `LITESTREAM_REPLICA_URL` in `.env` and the container replicates the whole database (sites,
events, goals, users and sessions) to object storage, one second behind at most:

| Store | `LITESTREAM_REPLICA_URL` | Credentials in `.env` |
|---|---|---|
| Amazon S3 | `s3://bucket/analytics` | `LITESTREAM_ACCESS_KEY_ID`, `LITESTREAM_SECRET_ACCESS_KEY` |
| S3-compatible (R2, B2, MinIO) | `s3://bucket/analytics?endpoint=<host>` | the same |
| Google Cloud Storage | `gs://bucket/analytics` | `GOOGLE_APPLICATION_CREDENTIALS`, the path of a service-account key you mount into the container |

When the container starts and `/data/analytics.db` is missing, it restores the database from the
replica first ([`entrypoint.sh`](../deploy/docker/entrypoint.sh)). A new server with the same
`.env` therefore comes back with all its data.

Once the replica holds data, set `REQUIRE_REPLICA=1`. A missing database with an empty replica
then stops the container instead of starting it with no data, so a wrong bucket name or lost
credentials are loud, not silent.

Only one container may replicate to a replica at a time. With Docker Compose that holds as long as
you stop the old container before you start a new one, which `docker compose up` does. Hosts that
start the new container first, like Cloud Run, need `REPLICA_LEASE=1`
([configuration](reference/configuration.md#litestream-and-the-container)). It works only on
Google Cloud with a `gs://` replica, because it signs in through the instance's service account.

> [!WARNING]
> Without a replica, your data is one file on one disk. To back it up by hand, stop the container
> first, because copying the file of a running server can give a damaged copy:
>
> ```sh
> docker compose -f deploy/docker/docker-compose.yml stop
> docker run --rm -v analytics_analytics-data:/data:ro -v "$PWD":/backup alpine \
>   tar -czf /backup/analytics-data.tar.gz -C /data .
> docker compose -f deploy/docker/docker-compose.yml start
> ```

### Keep older copies

The replica is the database as it is now, with about a day of history. Standalone copies protect you
from a mistake you notice later, and from losing the bucket.
[`backup.sh`](../deploy/docker/backup.sh), which is in the image, restores one from the replica, checks
it, removes the visitor salt and writes it to a folder, without touching the running server. The
container runs as user 10001, so give it the folder once:

```sh
sudo install -d -o 10001 -g 10001 /srv/analytics-backups
```

Then run this every day from cron or a systemd timer, in the repository's folder:

```sh
docker compose -f deploy/docker/docker-compose.yml run --rm --no-deps -T \
  -v /srv/analytics-backups:/backups -e BACKUP_DEST_DIR=/backups --entrypoint backup.sh analytics daily
```

Each run adds a file such as `daily/2026-12-07T030000Z.db.gz`. Copy the folder to another machine, and
delete old files yourself. To restore one, stop the server, delete its database as
[below](#restore), and unpack the file in its place:

```sh
docker compose -f deploy/docker/docker-compose.yml run --rm --no-deps -T \
  -v /srv/analytics-backups:/backups:ro --entrypoint sh analytics -c \
  'gunzip -c /backups/daily/2026-12-07T030000Z.db.gz > /data/analytics.db'
```

With a replica, point `LITESTREAM_REPLICA_URL` at a new path before you start the server again.

### Restore

Check what the replica holds before you touch the live database. This restores a copy inside a
throwaway container and checks it with `analytics db check` (SQLite's `quick_check` plus the
schema):

```sh
docker compose -f deploy/docker/docker-compose.yml run --rm --entrypoint sh analytics -c \
  'litestream restore -o /tmp/check.db "$LITESTREAM_REPLICA_URL" && analytics db check -path /tmp/check.db'
```

To replace the live database with the latest replica, stop the server, delete the database
files, and start again; the entry point restores from the replica:

```sh
docker compose -f deploy/docker/docker-compose.yml stop
docker compose -f deploy/docker/docker-compose.yml run --rm --entrypoint sh analytics -c 'rm -f /data/analytics.db*'
docker compose -f deploy/docker/docker-compose.yml up -d
```

To go back to an earlier moment instead, stop the server, delete the files as above, and restore
that moment into the volume yourself:

```sh
docker compose -f deploy/docker/docker-compose.yml run --rm --entrypoint sh analytics -c \
  'litestream restore -timestamp 2026-12-01T12:00:00Z -o /data/analytics.db "$LITESTREAM_REPLICA_URL"'
```

Before you start the server again, point `LITESTREAM_REPLICA_URL` at a new path, so the restored
file starts a fresh replica instead of being mixed with the old one's later history.

### Test the restore

A backup you have not restored is a hope. Two scripts prove that backup and restore work against
your image, using throwaway Docker volumes and a `file://` replica. They need `docker`, `curl`,
`gunzip` and `sqlite3`:

```sh
make docker
deploy/docker/test-restore.sh
deploy/docker/test-backup.sh
```

[`test-restore.sh`](../deploy/docker/test-restore.sh) sends events, deletes the database,
restarts with `REQUIRE_REPLICA=1` and checks every event came back. It also checks that an empty
replica with `REQUIRE_REPLICA=1` refuses to start, and that an existing database is never
overwritten by the replica. [`test-backup.sh`](../deploy/docker/test-backup.sh) kills the server
without warning and checks that every answered event is in the replica, then checks the
standalone backup script [`backup.sh`](../deploy/docker/backup.sh). That script writes gzipped
copies to a Google Cloud bucket and is used by the reference deployment. Its copies hold no
visitor salt ([privacy](privacy.md#where-an-old-salt-can-still-be)), and the test checks that too.

## Upgrading

1. Read [CHANGELOG.md](../CHANGELOG.md) for every version you skip. [Versioning](versioning.md) says
   what can change within 1.x.
2. Take a backup. With a replica, confirm it is recent (the check command above). Without one,
   stop the container and copy the volume.
3. Change the version in `ANALYTICS_IMAGE` in `deploy/docker/.env`, check out the same tag (here
   `v1.1.0`), and restart:

```sh
git fetch --tags && git checkout v1.1.0
docker compose -f deploy/docker/docker-compose.yml pull
docker compose -f deploy/docker/docker-compose.yml up -d --no-build
docker compose -f deploy/docker/docker-compose.yml exec analytics analytics version
```

If you build the image yourself, run the build command above instead of `pull` and `up`.

> [!IMPORTANT]
> The Compose project is named `analytics`. An install from before 7 December 2026 was named
> `docker` after its folder, and would start with an empty database. Add
> `COMPOSE_PROJECT_NAME=docker` to `deploy/docker/.env` to keep using its volume.

On start, the server applies any new database migrations, in order, before it listens. Migrations
are only ever added, never edited, so any earlier database can be brought up to date. They also
only move forward: a version refuses to start on a database that a newer one has migrated. To
roll back, restore the backup from before the upgrade and start the older version; events since
that backup are lost.

## Move to another server

> [!WARNING]
> Never run the old and the new server at once with the same replica: one of them loses its data.

1. Install Docker and the proxy on the new server, clone the same version there, and copy
   `deploy/docker/.env` over.
2. Stop the old server for good: `docker compose -f deploy/docker/docker-compose.yml down`. This
   keeps its volume.
3. Move the data. With a replica, set `REQUIRE_REPLICA=1` in the new `.env`; the first start restores
   the database. Without one, make `analytics-data.tar.gz` on the old server as under
   [backups](#what-is-replicated), copy it over, and unpack it into a new volume:

   ```sh
   docker compose -f deploy/docker/docker-compose.yml up --no-start
   docker run --rm -v analytics_analytics-data:/data -v "$PWD":/backup alpine \
     tar -xzf /backup/analytics-data.tar.gz -C /data
   ```

4. Start the new server: `docker compose -f deploy/docker/docker-compose.yml up -d`.
5. Point the domain name at it. Page views are lost between step 2 and the moment the name has moved.

## Uninstall

1. Remove the script tag from your sites.
2. Remove the container, the image and **all your data**:
   `docker compose -f deploy/docker/docker-compose.yml down --volumes --rmi all`.
3. Delete the replica's bucket and your backups, which still hold the data.
4. Delete the OAuth app at <https://github.com/settings/developers>, the proxy's entry and the DNS
   record.

## Run the binary without Docker

Each [release](https://github.com/martinzachariassen/analytics-mlz-no/releases) has binaries for Linux
and macOS with the dashboard inside. Download one, check it and unpack it:

```sh
gh release download v1.1.0 --repo martinzachariassen/analytics-mlz-no \
  --pattern '*_linux_amd64.tar.gz' --pattern checksums.txt
sha256sum --check --ignore-missing checksums.txt
gh attestation verify analytics_v1.1.0_linux_amd64.tar.gz --owner martinzachariassen
tar -xzf analytics_v1.1.0_linux_amd64.tar.gz
```

Run it with the same settings as environment variables:

```sh
DATABASE_PATH=/var/lib/analytics/analytics.db ADDR=127.0.0.1:8080 PROXY_HOPS=1 \
  PUBLIC_URL=https://analytics.example.com analytics_v1.1.0_linux_amd64/analytics serve
```

Two things the image does are left to you: the country file
([set `GEOIP_DB_PATH`](#country-lookup)) and Litestream, so back up the database file yourself.

## Troubleshooting

Read the log first: `docker compose -f deploy/docker/docker-compose.yml logs analytics`. Set
`LOG_LEVEL=debug` to see every rejected event and why.

| Symptom | Likely cause | Fix |
|---|---|---|
| Container exits: `PUBLIC_URL must use https when sign-in is enabled` | GitHub sign-in is set up and `PUBLIC_URL` is `http://` on a public name. | Use `https://` behind a proxy, or `http://localhost:8080` while testing. |
| Container exits: `PUBLIC_URL must be an origin without a path` | `PUBLIC_URL` has a path, such as `/dashboard`. | Use the bare origin. The dashboard cannot live under a path. |
| Container exits: `ALLOWED_GITHUB_USERS entry ... must be a username or username:numeric-id` | A typo, or an id with a leading zero or sign. | Copy the `id` from `api.github.com/users/<username>`. |
| Container exits: `GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET must be set together` | One of the two is empty. | Set both, or neither. |
| Container exits: `open geoip database` | `GEOIP_DB_PATH` points at a file that is missing or not a MaxMind database. | Fix the path or the mount, or remove the variable to start without countries. |
| Container exits: `REQUIRE_REPLICA=1 needs LITESTREAM_REPLICA_URL` | `REQUIRE_REPLICA=1` with no replica set. | Set `LITESTREAM_REPLICA_URL`, or `REQUIRE_REPLICA=0`. |
| Container exits after `litestream restore` fails, with `REQUIRE_REPLICA=1` | The database is missing and the replica is empty or unreachable. | Check the bucket, path and credentials. On a brand-new install, start once with `REQUIRE_REPLICA=0`. |
| GitHub shows "The redirect_uri is not associated with this application" | The callback URL in the OAuth app does not match `PUBLIC_URL`. | Set it to the `callback` value in the `github sign-in enabled` log line. |
| "This GitHub account is not allowed to sign in" | The account is not in `ALLOWED_GITHUB_USERS`, or its first sign-in has no id. | Add the `username:id` entry the `sign-in rejected` log line prints, and restart. |
| Sign-in page shows no GitHub button; log says `GITHUB_CLIENT_ID not set` | The OAuth variables did not reach the container. | Check `deploy/docker/.env`, then `up -d` again. |
| Events get `400 invalid event` | The site id is wrong, or the page is not on the site's domain. The log's `reason` says which. A site added from the CLI can take up to a minute to be accepted. | Compare `data-site` with `sites list`, and the page's domain with the site's. |
| Every visitor has the same country, or visitor counts are far too low | `PROXY_HOPS` is `0` behind a proxy. | Set `PROXY_HOPS=1` (one proxy) and restart. |
| Events get `429` under normal traffic | Same cause: all visitors share the proxy's rate limit. | Fix `PROXY_HOPS`. |
| Events get `503`; log says `database is over MAX_DATABASE_MB; ingestion paused` | The database passed the size limit. The dashboard keeps working; new events are dropped. | Delete spam with `analytics events purge`, lower `RETENTION_DAYS`, or raise `MAX_DATABASE_MB`. It resumes within 30 seconds. |
| Log says `replica sync failed; events are stored but not yet replicated` | Litestream cannot reach the bucket. Events are kept on disk. | Check the credentials and network. The log says `replica sync works again` when it recovers. Litestream's answer is in `err`: `replica sync: …` means the upload to the bucket was too slow or failed. |
| Warning `maintenance changes not yet replicated; the next sync replicates them`, often just after midnight UTC | On Cloud Run with request-based billing, the hourly maintenance run had no request open and so almost no CPU. | Nothing; the next request, or the instance stopping, replicates the change. Only if `replica sync failed` shows up too is something wrong. |