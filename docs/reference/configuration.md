# Configuration

This page lists every setting the analytics server reads, what each one does and why it exists.
It is for anyone who runs the server: you set these values once, in an `.env` file or in your
hosting platform, and rarely touch them again.

The server reads all its settings from environment variables. Nothing is required: with no
variables set it listens on port 8080, stores data in `data/analytics.db` and has no dashboard
sign-in. The code is [`internal/config`](../../apps/server/internal/config/config.go).

On this page:

- [How settings are read](#how-settings-are-read)
- [What to set for a real install](#what-to-set-for-a-real-install)
- [Address and URL](#address-and-url)
- [Sign-in](#sign-in)
- [Network and proxies](#network-and-proxies)
- [Storage and retention](#storage-and-retention)
- [Limits](#limits)
- [Logging](#logging)
- [Litestream and the container](#litestream-and-the-container)
- [Backup job](#backup-job)
- [Landing page and public demo](#landing-page-and-public-demo)
- [Development only](#development-only)
- [Settings the server refuses](#settings-the-server-refuses)
- [Build arguments](#build-arguments)

## How settings are read

- An empty variable counts as unset and gets its default.
- Number settings must be whole numbers of 0 or more. Anything else stops the server at startup
  with `NAME must be a non-negative integer`.
- On/off settings (`DEMO`, `DEV_LOGIN`, `LANDING_PAGE`, `REQUIRE_REPLICA`, `REPLICA_LEASE`, `BACKUP_EXPECT_DATA`) take `1` or `true`
  for on, `0` or `false` for off. Anything else is an error: `NAME must be 1, true, 0 or false`.
- A value that is wrong or a combination that is unsafe stops the server at startup with an
  error, instead of running half-configured. See
  [settings the server refuses](#settings-the-server-refuses).
- Every `analytics` command except `version` reads the same variables, so a broken setting also
  stops `analytics sites list`. See the [CLI reference](cli.md).
- With Docker Compose, copy `deploy/docker/.env.example` to `deploy/docker/.env` and edit it;
  the compose file loads it. Setting up the container is on the
  [self-hosting](../self-hosting.md) page.

At startup the server logs one `listening` line with the settings it uses (the client secret is
never logged), so you can check what it picked up.

## What to set for a real install

| Goal | Set |
|---|---|
| Try it on your own machine | Nothing |
| Sign in to the dashboard | `PUBLIC_URL`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `ALLOWED_GITHUB_USERS` |
| Run it behind a reverse proxy or CDN | `PROXY_HOPS` |
| Keep a continuous backup (Docker image) | `LITESTREAM_REPLICA_URL`, later `REQUIRE_REPLICA=1` |
| Delete old data automatically | `RETENTION_DAYS` |

## Address and URL

| Variable | Default | What it does and why |
|---|---|---|
| `PUBLIC_URL` | `http://localhost:8080` | The address where people open the dashboard, such as `https://analytics.example.com`. It must be an origin: `http` or `https`, a host, no path, query, fragment or user name. A trailing `/` is removed. The server uses it for the GitHub callback (`<PUBLIC_URL>/api/auth/github/callback`), for the redirect after sign-in, and as the one origin that is always allowed to change data (the [cross-origin check](api.md#authentication-and-the-cross-origin-check)). Its host is the only one whose landing page search engines may index (see [the dashboard](api.md#the-dashboard)). When it starts with `https://`, the session cookie gets the `Secure` flag and every response gets `Strict-Transport-Security`. It must be `https://` when GitHub sign-in is on, unless it points to localhost, because a session cookie sent over plain HTTP can be stolen on the way. |
| `PORT` | `8080` | The port to listen on, on every interface. Hosting platforms such as Cloud Run set it for you. |
| `TRACKER_ORIGIN` | none (the address the dashboard is opened on) | Where the dashboard's tracking snippet loads the script from, such as `https://t.example.com`. Set it when the same server also answers on a shorter host name. An origin, like `PUBLIC_URL`. |
| `ADDR` | `:$PORT` | The full listen address, such as `127.0.0.1:9000`. When set, it wins over `PORT`. Use it to listen on one interface only. |

## Sign-in

Dashboard sign-in uses a GitHub OAuth app. Creating the app is a step on the
[self-hosting](../self-hosting.md#create-a-github-oauth-app) page. Without these variables tracking still works, but
nobody can open the dashboard, and the log says `GITHUB_CLIENT_ID not set; dashboard sign-in is
disabled`.

| Variable | Default | What it does and why |
|---|---|---|
| `GITHUB_CLIENT_ID` | none | The client id of your GitHub OAuth app. Setting it turns sign-in on. |
| `GITHUB_CLIENT_SECRET` | none | The client secret of the same app. Must be set together with `GITHUB_CLIENT_ID`. Keep it out of version control. |
| `ALLOWED_GITHUB_USERS` | none | Who may sign in: a comma-separated list of GitHub users, each `username` or `username:id`, such as `octocat:583231`. Spaces around entries are ignored and usernames match without regard to case. The id is the numeric GitHub account id (`curl -s https://api.github.com/users/<username>` shows it). A user's first sign-in needs the `username:id` form: a username alone could be claimed by whoever registers it next, the id cannot. After the first sign-in, the username alone is enough. An account renamed at GitHub needs `username:id` again for its first sign-in under the new name. The list is checked on every request, so removing someone signs them out at once and deletes their sessions. Required when `GITHUB_CLIENT_ID` is set. |

> [!NOTE]
> Everyone on the list sees and can change every site. The dashboard is built for one person or
> one team that trusts each other.

## Network and proxies

| Variable | Default | What it does and why |
|---|---|---|
| `PROXY_HOPS` | `0` | How many reverse proxies you run in front of the server. The server needs each visitor's IP address (in memory only, never stored) to count visitors, look up the country and apply rate limits. With `0` it uses the address of the TCP connection. With `n` it takes the `n`-th address from the right of the `X-Forwarded-For` header, the address your outermost proxy saw; entries further left are written by the client and cannot be trusted. Use `0` with no proxy, `1` behind one proxy (nginx, Caddy, Traefik, or Cloud Run alone) and `2` behind Firebase Hosting in front of Cloud Run. |

> [!WARNING]
> A wrong `PROXY_HOPS` gives no error. Too low, and every visitor looks like your proxy: one
> visitor, one country, and the rate limits block real traffic. Too high, and visitors can
> choose their own address. Check it after every change to your proxies; the
> [self-hosting](../self-hosting.md#put-it-behind-https) page shows how.

## Storage and retention

| Variable | Default | What it does and why |
|---|---|---|
| `DATABASE_PATH` | `data/analytics.db` (relative to the working directory); `/data/analytics.db` in the Docker image | The SQLite file that holds everything. Its folder is created if it is missing. SQLite also keeps `-wal` and `-shm` files next to it; back up the folder, not the file alone, or use Litestream. |
| `RETENTION_DAYS` | `0` (keep forever) | Deletes events older than this many days. The check runs at startup, every hour and just after midnight UTC. Set it when you do not want to keep data longer than you need it; see [privacy](../privacy.md#retention-and-deletion). |
| `GEOIP_DB_PATH` | none; the Docker image sets it to its bundled DB-IP Lite Country database | A country database in MaxMind format (`.mmdb`), used to turn an IP address into a country code. Without it no country is recorded and the log says `GEOIP_DB_PATH not set; country will not be recorded`. A path that cannot be opened stops `serve` at startup. |

## Limits

These protect a small server from floods. The fixed per-client and per-visitor limits are listed
in the [API reference](api.md#limits).

| Variable | Default | What it does and why |
|---|---|---|
| `INGEST_RATE_LIMIT` | `200` | The most events per second the server accepts from all clients together, with a burst of twice that. SQLite has one writer, and this keeps a flood from queuing behind it. Events over the limit get `503` with `Retry-After: 5`. `0` turns the global limit off; the per-client limits stay. |
| `MAX_DATABASE_MB` | `5120` (5 GiB) | Stops accepting events (`503`) while the database is larger than this many megabytes (MiB), so a flood cannot fill the disk, or the memory on a host where the disk lives in memory, such as Cloud Run. The size is the space in use, not counting free pages or the WAL, and is read at most every 30 seconds. The dashboard keeps working. To resume, delete events or raise the limit; `0` turns it off. Set it below the free space on your disk. The log says `database is over MAX_DATABASE_MB; ingestion paused` when it starts and `ingestion resumed` when it ends. |

## Logging

| Variable | Default | What it does and why |
|---|---|---|
| `LOG_LEVEL` | `info` | The lowest level that is logged: `debug`, `info`, `warn` (or `warning`) or `error`, in any case. `debug` also logs every event that was dropped by a rate limit, the bot filter or the size limit, which is useful while you look into a flood and noisy otherwise. |

Logs are JSON lines on standard output, with the level in `severity` and the text in `message`,
the names Google Cloud Logging reads. What the logs contain is on the [privacy](../privacy.md#logs)
page.

## Litestream and the container

The Docker image runs the server under [Litestream](https://litestream.io), which copies every
change to the database to object storage (the replica). These variables are read by the image's
start script, [`deploy/docker/entrypoint.sh`](../../deploy/docker/entrypoint.sh), and by
Litestream through [`deploy/docker/litestream.yml`](../../deploy/docker/litestream.yml), not by
the Go server, except `LITESTREAM_SOCKET` and the replica lease's settings. Backups and restores are on the
[self-hosting](../self-hosting.md#backups-and-restore) page.

| Variable | Default | What it does and why |
|---|---|---|
| `LITESTREAM_REPLICA_URL` | none (no replica) | Where Litestream keeps the replica, such as `s3://bucket/analytics` or `gs://bucket/analytics`. When set, `serve` restores the database from the replica if the file is missing, then runs with Litestream copying each change within a second. |
| `REQUIRE_REPLICA` | `0` | `1` makes a missing database plus an empty replica a startup error, instead of a quiet start with no data. It is also an error without `LITESTREAM_REPLICA_URL`, so a forgotten URL cannot start a server without backups. Leave it `0` for the very first start, when the replica is empty by design, and set it to `1` once the replica holds data. |
| `LITESTREAM_SOCKET` | none; the image sets `/tmp/litestream.sock` whenever it runs Litestream | Litestream's control socket. When set, the server answers an accepted event only after Litestream has copied it to the replica, waiting at most 2 seconds, so an event the browser was told is saved never lives on the server alone. The event is stored either way. A failing sync is logged once (`replica sync failed`) and again when it works (`replica sync works again`). You do not set it yourself. |
| `REPLICA_LEASE` | `0` | `1` makes sure only one instance writes the database and its replica at a time, for hosts that sometimes run two, like Cloud Run during a deploy. Two writers, even for seconds, lose the events one of them stored and leave overlapping files in the replica. The instances take turns through a small lease object next to the replica, `<replica>.lease`: a starting instance waits for it before it restores, and writes nothing without it. An instance of a newer Cloud Run revision asks the holder to hand over; the holder stops, replicates its last writes and releases it. Requests that arrive while an instance cannot hold the lease get `503` with `Retry-After`. Only for a `gs://` replica on Google Cloud, where the instance's service account writes the lease. How it works: [deploy/gcp](../../deploy/gcp/README.md#how-a-deploy-hands-over-the-database). |
| `REPLICA_LEASE_OWNER` | none; the image sets a random one with `REPLICA_LEASE=1` | Identifies the instance in the lease, so `analytics lease acquire` and the server it starts hold it together. You do not set it yourself. |
| `K_SERVICE`, `K_REVISION` | set by Cloud Run | The service and revision of the instance. With `REPLICA_LEASE=1`, the number in the revision name (`analytics-00042-xyz` is 42) decides which revision is newer and may ask for a handover. Revisions named with a custom suffix have no number and never ask; they wait until the lease is released or expires. |
| `LITESTREAM_ACCESS_KEY_ID`, `LITESTREAM_SECRET_ACCESS_KEY` | none | Read by Litestream: credentials for an S3 or S3-compatible replica. Litestream also reads the standard `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, which win when both are set. |
| `GOOGLE_APPLICATION_CREDENTIALS` | none | Read by Litestream: the path to a mounted Google service account key, for a `gs://` replica outside Google Cloud. On Google Cloud the service account of the instance is used instead. |

The image also sets `DATABASE_PATH=/data/analytics.db`, `GEOIP_DB_PATH` (the bundled country
database) and `PORT=8080`. Its health check calls `GET /healthz` on the port in `ADDR` or
`PORT`.

## Backup job

The image also ships [`deploy/docker/backup.sh`](../../deploy/docker/backup.sh), which restores the
newest state from the replica, checks it with `analytics db check`, and uploads it as a gzipped
SQLite file. A damaged copy fails the job and is never uploaded. The Google Cloud setup runs it
on a schedule; see [deploy/gcp](../../deploy/gcp/README.md#backups).

| Variable | Default | What it does and why |
|---|---|---|
| `LITESTREAM_REPLICA_URL` | none | Required. The replica to restore from, the same value the server uses. |
| `BACKUP_BUCKET` | none | The Google Cloud Storage bucket to upload to, with the job's own service account. Required unless `BACKUP_DEST_DIR` is set. |
| `BACKUP_DEST_DIR` | none | Writes to this local folder instead of a bucket. Used by the tests in `deploy/docker/test-backup.sh`. |
| `OFFSITE_BACKUP_BUCKET` | none | A bucket in another project that also gets each daily backup (hourly ones stay in `BACKUP_BUCKET`), so one deleted project does not take every copy with it. |
| `OFFSITE_BACKUP_DEST_DIR` | none | A local folder for the off-site copy, for tests. |
| `BACKUP_EXPECT_DATA` | `0` | `1` makes an empty replica an error instead of "nothing to back up yet". Once a service has data, an empty replica means it was lost, and a backup that reports success would hide that. |

## Landing page and public demo

| Variable | Default | What it does and why |
|---|---|---|
| `DEMO` | off | `1` serves a public, read-only dashboard that anyone can open without signing in: every request is answered as the fixed user `demo`, and no session or cookie is created. Every `/api` request other than `GET` and `HEAD` is refused with `403 demo is read-only`, `/api/event` accepts no events, and the dashboard API is rate limited per client and per upstream address (`429`). Fill the database with `analytics seed -public`, which contains nothing but made-up sites, a year of traffic back and a year ahead. The server opens that file immutable: it runs no migrations and no maintenance, writes nothing, and refuses to start unless the file has exactly this version's migrations, so seed it again with each release. A query never counts an event after the current time, so the traffic ahead shows up as its time comes. The server refuses it together with GitHub sign-in or `DEV_LOGIN`. `make demo` sets it. |
| `LANDING_PAGE` | off | `1` shows a page at `/` that presents mlz analytics to visitors, and lets search engines index it on `PUBLIC_URL`'s host. It is the project's own front page, for analytics.mlz.no, so a server of your own shows a plain sign-in page instead. `/login` is that sign-in page either way. Firebase Hosting serves `/` without asking the server, so there it is a [build argument](#build-arguments). |
| `DEMO_URL` | none | An absolute `http(s)` URL. The landing page links to it from the header, the hero, the dashboard pictures, the feature cards and the closing call, and takes the place of "Sign in with GitHub" in the hero; the header keeps its "Sign in" link. The pictures and feature cards link to pages of the sites `analytics seed -public` creates (`/sites/coffeeroasts`, `/sites/fjordwriting`). Empty hides every link. |
| `TRACKER_SCRIPT_URL` | none | An absolute `http(s)` URL of a tracking script, such as `https://analytics.example.com/api/script.js`. The landing page, for a visitor who is not signed in, and the public demo load it and count their own page views and a few clicks (`demo-open`, `sign-in`, `self-host`, `faq-open`, `demo-period`, `demo-filter`, `demo-exit`), with `utm_*` tags from the page's URL. The signed-in dashboard never loads it. Its origin is added to `script-src` and `connect-src` in the embedded dashboard's Content-Security-Policy; behind Firebase Hosting, use the dashboard's own origin, which `firebase.json` already allows. Set together with `TRACKER_SITE_ID`; empty loads nothing. |
| `TRACKER_SITE_ID` | none | The site id the script counts in, from the instance that serves `TRACKER_SCRIPT_URL`. |

## Development only

| Variable | Default | What it does and why |
|---|---|---|
| `DEV_LOGIN` | off | `1` signs everyone who opens the dashboard in as the user `dev`, with no provider, so you can work on the dashboard without a GitHub app. Because it lets anyone in, the server refuses it unless `PUBLIC_URL` is a plain `http` address on `localhost`, `127.0.0.1` or `::1` and GitHub sign-in is off, and the dev sign-in answers only requests from the same machine, not ones a proxy or tunnel there says it forwards. `analytics seed` also requires it, except with `-public`, so it cannot wipe a production database or fill one with made-up traffic. `make dev` sets it. |

## Settings the server refuses

The server checks these at startup and exits with the message shown.

| Condition | Message | Why |
|---|---|---|
| `PUBLIC_URL` is not an `http` or `https` URL with a host | `PUBLIC_URL must be an absolute http(s) URL` | The callback and the cross-origin check need a full origin. |
| `PUBLIC_URL` has a path, query, fragment or user name | `PUBLIC_URL must be an origin without a path` | The dashboard is served from the root of its origin. |
| Only one of `GITHUB_CLIENT_ID` and `GITHUB_CLIENT_SECRET` is set | `GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET must be set together` | Sign-in cannot work with half the credentials. |
| `GITHUB_CLIENT_ID` is set and `ALLOWED_GITHUB_USERS` is empty | `ALLOWED_GITHUB_USERS must list at least one GitHub username` | Nobody could sign in. |
| An `ALLOWED_GITHUB_USERS` entry has an empty name, or an id that is not a positive whole number without leading zeros | `ALLOWED_GITHUB_USERS entry "…" must be a username or username:numeric-id` | An id that GitHub never sends in that form would silently never match. |
| GitHub sign-in is on and `PUBLIC_URL` is `http://` on a host other than localhost | `PUBLIC_URL must use https when sign-in is enabled` | The session cookie would travel unencrypted. |
| `DEV_LOGIN=1` and `PUBLIC_URL` is not `http://` on localhost | `DEV_LOGIN=1 requires PUBLIC_URL on localhost` | Dev sign-in lets anyone in. |
| `DEV_LOGIN=1` together with GitHub sign-in | `DEV_LOGIN=1 cannot be combined with GitHub sign-in` | A production setup must never also have the open door. |
| `DEMO=1` together with GitHub sign-in or `DEV_LOGIN=1` | `DEMO=1 cannot be combined with GitHub sign-in or DEV_LOGIN=1` | A public demo must not have a way to sign in to anything. |
| Only one of `TRACKER_SCRIPT_URL` and `TRACKER_SITE_ID` is set | `TRACKER_SCRIPT_URL and TRACKER_SITE_ID must be set together` | The script cannot count without a site. |
| `TRACKER_ORIGIN` is not an `http(s)` origin | `TRACKER_ORIGIN must be an absolute http(s) URL`, or `must be an origin without a path` | The value ends up in the tracking snippet, followed by `/api/script.js`. |
| `DEMO_URL` or `TRACKER_SCRIPT_URL` is not an `http(s)` URL with a plain host | `DEMO_URL must be an absolute http(s) URL` (or `TRACKER_SCRIPT_URL`) | The values end up in links and in the Content-Security-Policy. |
| `LOG_LEVEL` is not one of the four levels | `LOG_LEVEL must be debug, info, warn or error` | A typo should not hide logs. |
| An on/off setting is not `1`, `true`, `0` or `false` | `NAME must be 1, true, 0 or false` | A typo should not quietly leave a setting off. |
| A number setting is negative or not a number | `NAME must be a non-negative integer` | A typo should not turn a limit off. |
| `REQUIRE_REPLICA=1` without `LITESTREAM_REPLICA_URL` (Docker image) | `REQUIRE_REPLICA=1 needs LITESTREAM_REPLICA_URL` | A server that must have a replica cannot run without one. |
| `REPLICA_LEASE=1` without a `gs://` `LITESTREAM_REPLICA_URL` | `REPLICA_LEASE=1 needs a gs:// LITESTREAM_REPLICA_URL` | The lease is stored next to the replica in Cloud Storage. |
| `REPLICA_LEASE=1` together with `DEMO=1` | `REPLICA_LEASE=1 cannot be combined with DEMO=1` | The demo writes nothing, so there is nothing to take turns on. |

## Build arguments

These are not environment variables: they are set when you build the Docker image with
`docker build --build-arg NAME=value`. See
[`deploy/docker/Dockerfile`](../../deploy/docker/Dockerfile).

| Argument | Default | What it does and why |
|---|---|---|
| `VERSION` | `dev` | The version `analytics version` prints. The release workflow sets it to the tag; the Compose file passes it on from the shell. |
| `SEEDED_AT` | empty | Only for the `demo` target (`make docker-demo`, `make deploy-demo`, CI), which needs it: the time the demo database is seeded as of, such as `2026-12-08T10:00:00Z`. Its data runs a year back and a year ahead of it. It has to change on every build, or Docker reuses a cached database with old dates; `make` passes the current time. The image's `org.opencontainers.image.created` label is set from it too. |
| `DBIP_MONTH` | empty | Which monthly DB-IP Lite Country file to bundle, as `YYYY-MM`. Empty takes this month, or last month early in the month before the new file is out. Set it for a build you can repeat byte for byte. |
| `LANDING_PAGE` | empty | For `make web` and `make deploy-web`, and a repository variable that Terraform's `landing_page` gives a value: `1` builds a dashboard that shows the landing page at `/`, for a host that serves it as static files, such as Firebase Hosting. The Docker image uses the [setting](#landing-page-and-public-demo) of the same name instead. |
| `SITE_URL` | empty | The address the dashboard is served at, such as `https://analytics.example.com`, usually `PUBLIC_URL`. A link to the page shared in Slack, iMessage or on social media shows a picture only when its URL is absolute, and the page is static, so the build has to know the host. Empty leaves the picture's URL relative, which some apps still follow. It also becomes the page's canonical link, which points search engines from other hosts serving the same page to this one. |
