# Configuration

> **TL;DR** — The server reads all its configuration from environment variables. Nothing is
> required: with no variables set it listens on `:8080` and stores data in `data/analytics.db`.
> To sign in to the dashboard, set `PUBLIC_URL`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` and
> `ALLOWED_GITHUB_USERS`.

**Read this if:** you are deploying or running the server and want to know what a setting does.

## Environment variables

Read by `apps/server/internal/config/config.go`, except `LITESTREAM_REPLICA_URL` and
`REQUIRE_REPLICA`, which `deploy/docker/entrypoint.sh` reads. For Docker, copy
`deploy/docker/.env.example` to `deploy/docker/.env` and edit it; the compose file loads it.

| Variable | Default | Description |
|---|---|---|
| `PORT` / `ADDR` | `8080` / `:$PORT` | Listen address |
| `DATABASE_PATH` | `data/analytics.db` (Docker: `/data/analytics.db`) | SQLite file |
| `GEOIP_DB_PATH` | – (Docker: bundled DB-IP Lite) | MaxMind-format country database (DB-IP Lite). Without it, no country is recorded |
| `PROXY_HOPS` | `0` | Number of trusted reverse proxies in front of the server: 1 for Cloud Run or nginx, 2 for Firebase → Cloud Run. See [below](#proxy_hops) |
| `RETENTION_DAYS` | `0` | Delete events older than N days, checked at startup and hourly (0 = keep forever) |
| `INGEST_RATE_LIMIT` | `200` | Max accepted events per second across all clients. Extra events get `503` (0 = no global limit) |
| `MAX_DATABASE_MB` | `0` | Pause ingestion (`503`) while the database is larger than this. The dashboard keeps working (0 = no limit) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. `debug` also logs every event dropped by rate limits or bot filtering |
| `PUBLIC_URL` | `http://localhost:8080` | Dashboard URL. Used for the OAuth callback and as the only origin allowed to make changes (every `POST`, `PATCH` and `DELETE` on the dashboard API and `/api/auth/*`). Must be an origin with no path. Must be `https://` when GitHub sign-in is on (localhost excepted); https also turns on Secure cookies and HSTS |
| `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET` | – | GitHub OAuth App credentials. Setting the id turns on sign-in |
| `ALLOWED_GITHUB_USERS` | – | Comma-separated GitHub users allowed to sign in, each `username` or `username:id` (the numeric account id). The first sign-in of an account needs the `username:id` form; see [self-hosting](../guides/self-hosting.md#3-dashboard-sign-in-github). Checked on every request: removing an entry signs that user out |
| `LITESTREAM_REPLICA_URL` | – | Docker image only: continuous backup, e.g. `gs://bucket/analytics` or `s3://bucket/analytics`. S3 needs `LITESTREAM_ACCESS_KEY_ID` and `LITESTREAM_SECRET_ACCESS_KEY` (or the `AWS_*` variables); GCS outside Google Cloud needs `GOOGLE_APPLICATION_CREDENTIALS` pointing at a mounted service-account key |
| `REQUIRE_REPLICA` | `0` | Docker image only: `1` makes a missing database plus an empty replica a startup error instead of a fresh, empty start. Leave it `0` for the very first start; set it once the replica holds data, so a lost replica stops the server instead of quietly starting with nothing. Without `LITESTREAM_REPLICA_URL` it is a startup error too, so a forgotten URL cannot start an unreplicated server |
| `LITESTREAM_SOCKET` | – (Docker with `LITESTREAM_REPLICA_URL`: `/tmp/litestream.sock`) | Litestream's control socket. When set, `POST /api/event` answers a stored event only once Litestream has it in the replica (at most 2 seconds; the event is stored either way), so an accepted event never lives only on the server. `entrypoint.sh` sets it whenever it runs Litestream, and `litestream.yml` opens the socket at that path; you never set it yourself. A failing sync is logged once (`replica sync failed`) and once more when it works again |
| `DEV_LOGIN` | – | `1` signs everyone in as `dev`. Local development only: refused unless `PUBLIC_URL` is on `localhost` and GitHub sign-in is off, and the dev sign-in only answers connections from the loopback interface. Also required for `analytics seed -reset` |

> [!WARNING]
> A wrong `PROXY_HOPS` breaks visitor counting, countries and rate limiting without any error.
> Check it after every deploy and every change to your proxies.

## Terraform variables (Google Cloud)

`deploy/gcp/terraform/main` passes these to Cloud Run (`deploy/gcp/terraform/main/run.tf`). Set them in
`terraform.tfvars`. Defaults are in `deploy/gcp/terraform/main/variables.tf`.

| Terraform variable | Environment variable | Terraform default |
|---|---|---|
| `domain` | `PUBLIC_URL` (`https://<domain>`) | – |
| `proxy_hops` | `PROXY_HOPS` | `2` |
| `retention_days` | `RETENTION_DAYS` | `0` |
| `ingest_rate_limit` | `INGEST_RATE_LIMIT` | `50` |
| `max_database_mb` | `MAX_DATABASE_MB` | `200` |
| `log_level` | `LOG_LEVEL` | `info` |
| `github_client_id` | `GITHUB_CLIENT_ID` | – |
| `allowed_github_users` | `ALLOWED_GITHUB_USERS` | `[]` |
| (Secret Manager `github-client-secret`) | `GITHUB_CLIENT_SECRET` | placeholder; see [deploy guide](../guides/deploy-gcp.md#3-github-client-secret) |
| `replica_path` (in bucket `<project_id>-db`) | `LITESTREAM_REPLICA_URL` (`gs://<project_id>-db/<replica_path>`, service and backup job) | `analytics` |
| `require_replica` | `REQUIRE_REPLICA` on the service, `BACKUP_EXPECT_DATA` on the backup job | `false` |
| `offsite_backup_project`, `offsite_backup_location` | `OFFSITE_BACKUP_BUCKET` on the backup job (`<project_id>-backups-offsite`, in that project and location) | – (no off-site copy) |

`require_replica` must stay `false` for the very first deploy, because the replica is empty by
design. Set it to `true` once the service has data: a lost replica then stops the service from
starting empty, and the backup job fails (and alerts) instead of reporting "nothing to back up".
Change `replica_path` only when restoring from a backup file; see
[the runbook](../operations/runbook.md#restore-the-database-from-a-backup).

Other variables only affect infrastructure: `project_id` (required), `region`, `scheduler_region`, `service_name`,
`extra_domains`, `alert_email`, `backup_hourly_retention_days`, `backup_daily_retention_days`,
`offsite_backup_retention_days` (default 90: no off-site file can be deleted before then),
`offsite_backup_locked` (default `false`; `true` locks that retention for good, see the
[deploy guide](../guides/deploy-gcp.md#off-site-backup-copy)) and `github_repository` (`owner/name`; lets that repository's `production` environment deploy from
GitHub Actions, empty by default).

## GitHub repository variables (Deploy workflow)

`.github/workflows/deploy.yml` reads these repository variables (not secrets; none of them grant
access on their own). Without `GCP_PROJECT_ID` the workflow skips itself. The first four come
from `terraform output github_deploy_variables`; see the
[deploy guide](../guides/deploy-gcp.md#deploy-on-merge-to-main-github-actions).

| Variable | Description |
|---|---|
| `GCP_PROJECT_ID` | GCP project to deploy to |
| `GCP_REGION` | Region of Cloud Run and Artifact Registry |
| `GCP_WORKLOAD_IDENTITY_PROVIDER` | Full name of the Workload Identity provider (`projects/<number>/locations/global/workloadIdentityPools/github/providers/github`) |
| `GCP_DEPLOY_SERVICE_ACCOUNT` | The `analytics-deploy` service account the workflow acts as |
| `TRACKER_ORIGIN` | Optional. Host the dashboard's "Tracking code" snippet points at, as with `make web TRACKER_ORIGIN=…` |

## Build arguments (Docker image)

| Argument | Default | Description |
|---|---|---|
| `VERSION` | `dev` | Printed by `analytics version`; the release workflow sets it to the tag |
| `DBIP_MONTH` | empty | DB-IP Lite Country release to bundle, as `YYYY-MM`. Empty takes this month, falling back to last month early in the month. Set it for a reproducible build. The release workflow sets it to the month before the tagged commit, which is always published and the same on every rebuild |
| `TRACKER_ORIGIN` | empty | Origin the embedded dashboard's "Tracking code" snippet points at (`VITE_TRACKER_ORIGIN`). Empty uses the dashboard's own origin, which is right when the image serves both. Production builds the dashboard outside the image (`make web TRACKER_ORIGIN=…`), so none of the Makefile, CI or release builds set it |

## Backup job (`backup.sh`)

`deploy/docker/backup.sh` restores the newest state from the Litestream replica, checks it with
`analytics db check` (a damaged database fails the job and is never uploaded) and uploads it as
a gzipped SQLite file. Terraform runs it as a Cloud Run Job (`deploy/gcp/terraform/main/backup.tf`).

| Variable | Default | Description |
|---|---|---|
| `LITESTREAM_REPLICA_URL` | – | Required. The replica to restore from, as for the server |
| `BACKUP_BUCKET` | – | Bucket to upload to, with the job's service account (from the metadata server). Required unless `BACKUP_DEST_DIR` is set |
| `BACKUP_DEST_DIR` | – | Writes to this local folder instead of a bucket, for tests (`deploy/docker/test-backup.sh`) |
| `OFFSITE_BACKUP_BUCKET` | – | Bucket in another project that also gets every **daily** backup (hourly ones stay in `BACKUP_BUCKET`). Terraform sets it from `offsite_backup_project` |
| `OFFSITE_BACKUP_DEST_DIR` | – | Local folder for the off-site copy instead of a bucket, for tests |
| `BACKUP_EXPECT_DATA` | `0` | `1` makes an empty replica an error instead of a skipped backup: once a service has data, an empty replica means it was lost. Terraform sets it from `require_replica` |

## `PROXY_HOPS`

The server takes the client IP from `X-Forwarded-For` and skips `PROXY_HOPS` trusted proxies,
counting from the right. The IP is used only in memory, for the daily visitor hash, the country
lookup and rate limiting. It is never stored.

| Setup | Value |
|---|---|
| Server reachable directly (e.g. `docker compose` on a VM, no proxy) | `0` |
| One reverse proxy (nginx, Caddy, Traefik, Cloud Run alone) | `1` |
| Firebase Hosting → Cloud Run | `2` |

If every visitor looks like the same person, or countries are wrong, the value is too low or too
high. See the [runbook](../operations/runbook.md#wrong-countries-or-every-visitor-looks-the-same).

## Next steps

- [Self-hosting](../guides/self-hosting.md) or [deploying to Google Cloud](../guides/deploy-gcp.md)
- [Runbook](../operations/runbook.md)
