# Google Cloud reference deployment

This folder holds the Google Cloud setup that runs the analytics for mlz.no. It is an example, not
the main way to run the project: most people should run the Docker image on a server of their own
([self-hosting](../../docs/self-hosting.md)). Read on if you want the same setup on Google Cloud,
or if you operate mlz.no and something needs attention.

On this page:

- [What it is](#what-it-is)
- [Architecture](#architecture)
- [Setup](#setup)
- [How deploys happen](#how-deploys-happen)
- [Terraform variables](#terraform-variables)
- [Backups](#backups)
- [Monitoring](#monitoring)
- [Runbook](#runbook)

## What it is

Two Terraform stacks create everything: [`terraform/bootstrap`](terraform/bootstrap/main.tf)
makes the project and the bucket for Terraform state, and [`terraform/main`](terraform/main/main.tf)
makes the rest. The server runs on Cloud Run, the dashboard on Firebase Hosting, and the database
is a SQLite file that Litestream copies to Cloud Storage.

Cost is kept low by design rather than by a number we can promise:

- **Scale to zero.** Cloud Run starts an instance on the first request and stops it when idle,
  with request-based billing (`cpu_idle = true`), so an idle site costs almost nothing.
- **At most one instance** (`max_instance_count = 1`). SQLite allows one writer, and Litestream
  must be the only process writing the replica. The cap also limits what a flood can cost.
- **A budget alert.** The bootstrap stack emails the billing admins at 50 % and 90 % of
  `monthly_budget` (default 5, in `budget_currency`) and when forecast spend reaches 100 %.
- **Small storage.** Old server images are deleted after 7 days (the newest 3 are kept) to stay
  inside Artifact Registry's free storage, and the off-site copy uses Coldline.

The price of scaling to zero is a cold start: the first request after an idle period waits while
Litestream restores the database.

## Architecture

```mermaid
flowchart LR
  browser["Visitors and dashboard users"] --> hosting["Firebase Hosting"]
  hosting -- "/api/** rewrite" --> run["Cloud Run: Litestream + analytics, max 1 instance"]
  secret["Secret Manager"] --> run
  run -- "replicates every change" --> db[("Replica bucket")]
  db --> job["Backup job, hourly and daily"]
  job --> backups[("Backups bucket")]
  job -- "daily, optional" --> offsite[("Off-site bucket, other project")]
  gha["GitHub Actions"] -- "Workload Identity Federation" --> run
  gha --> hosting
  run --> monitoring["Cloud Monitoring alerts"]
```

Firebase Hosting serves the dashboard's files and passes every `/api/**` request to Cloud Run
([`apps/web/firebase.json`](../../apps/web/firebase.json)). The dashboard, the API and the tracking
script therefore share one origin. Firebase forwards only a cookie named `__session`, which is why
the dashboard's session cookie has that name. The container ([`deploy/docker`](../docker/Dockerfile)) starts Litestream, which
restores the database if the instance has none and then runs the server as a child process
([`entrypoint.sh`](../docker/entrypoint.sh)).

| Resource | File | Why |
|---|---|---|
| Project, APIs, billing budget | [`bootstrap/main.tf`](terraform/bootstrap/main.tf) | Everything else needs them. The project has `deletion_policy = "PREVENT"`. |
| `PROJECT_ID-tfstate` bucket | [`bootstrap/main.tf`](terraform/bootstrap/main.tf) | Terraform state for both stacks, versioned (10 old versions kept), so a bad apply can be undone. |
| Cloud Run service `analytics` | [`main/run.tf`](terraform/main/run.tf) | Runs the server: 1 CPU, 512 MiB, at most one instance, probes on `/healthz`. |
| Artifact Registry `analytics` | [`main/main.tf`](terraform/main/main.tf) | Server images. Kept 7 days or newest 3: that is the rollback window. |
| `PROJECT_ID-db` bucket | [`main/main.tf`](terraform/main/main.tf) | The Litestream replica. Soft delete is off, because Litestream creates and deletes many small files. |
| Secret `github-client-secret` | [`main/main.tf`](terraform/main/main.tf) | The GitHub OAuth client secret, read by Cloud Run as `latest`. Terraform only writes a placeholder, so the real value never enters Terraform state. |
| Service accounts `analytics-run`, `analytics-backup`, `analytics-scheduler` | [`main/main.tf`](terraform/main/main.tf), [`main/backup.tf`](terraform/main/backup.tf) | One identity per job, each with only the access it needs. The default compute account loses its project-wide editor role. |
| Firebase Hosting site and custom domains | [`main/hosting.tf`](terraform/main/hosting.tf) | Serves the dashboard, the HTTPS certificate and the `/api/**` rewrite. DNS stays outside Terraform. |
| Backup job, two schedules, `PROJECT_ID-backups` bucket | [`main/backup.tf`](terraform/main/backup.tf) | Plain gzipped copies of the database, independent of the replica. |
| `PROJECT_ID-backups-offsite` bucket | [`main/offsite.tf`](terraform/main/offsite.tf) | Optional copy of the daily backup in another project and region. |
| Alerts, uptime check | [`main/monitoring.tf`](terraform/main/monitoring.tf) | Email when something breaks. Only with `alert_email`. |
| Log exclusion `analytics-run-requests` | [`main/logging.tf`](terraform/main/logging.tf) | Drops Cloud Run's own request log for both services, because it holds IP addresses and user agents. See [Logs](#logs). |
| Operations dashboard | [`main/dashboard.tf`](terraform/main/dashboard.tf) | Requests, latency, memory, instances, backups and server warnings on one page. |
| Identity pool `github`, account `analytics-deploy` | [`main/deploy.tf`](terraform/main/deploy.tf) | Lets GitHub Actions deploy without a stored key. Only with `github_repository`. |
| Cloud Run service `analytics-demo`, Artifact Registry `analytics-demo`, account `analytics-demo`, domain mapping | [`main/demo.tf`](terraform/main/demo.tf) | The public demo: read-only, made-up data baked into the image, no role, no bucket, no secret. One image kept. Only with `demo_domain`. |

## Setup

Allow about an hour; most of it is waiting for DNS and the certificate.

**1. Prerequisites.** Install `gcloud`, Docker with `buildx`, and the pinned Terraform and Bun
(`mise install && bun install`, which also brings the Firebase CLI). You need a Google Cloud
billing account and a domain whose DNS you control. Sign in:

```sh
gcloud auth login
gcloud auth application-default login
bunx firebase-tools login
```

**2. Bootstrap.** Create `deploy/gcp/terraform/bootstrap/terraform.tfvars` with `project_id`
(globally unique), `billing_account` (`gcloud billing accounts list`) and, if your billing account
is not in US dollars, `budget_currency`. Then:

```sh
cd deploy/gcp/terraform/bootstrap
terraform init
terraform apply
```

**3. Move the bootstrap state into the bucket.** The state starts on your machine and is the only
record of the project and budget. Keep a copy, then migrate it:

```sh
cp terraform.tfstate ~/terraform.tfstate.bootstrap-backup
cp backend.tf.example backend.tf
terraform init -migrate-state -backend-config=bucket=PROJECT_ID-tfstate
terraform plan   # must say: No changes
```

`backend.tf` is git-ignored because on a first run the bucket does not exist yet.

**4. Create a GitHub OAuth app** (GitHub: Settings, Developer settings, OAuth Apps). Set the
homepage to `https://DOMAIN` and the callback URL to exactly
`https://DOMAIN/api/auth/github/callback`. Keep the client id and generate a client secret.

**5. Configure and apply the main stack.**

```sh
cd ../main
cp terraform.tfvars.example terraform.tfvars
terraform init -backend-config=bucket=PROJECT_ID-tfstate
terraform apply
```

Set at least `project_id`, `domain`, `github_client_id` and `allowed_github_users` in
`terraform.tfvars` first; each user is `"login:id"` with the numeric GitHub account id, which the
first sign-in needs ([self-hosting](../../docs/self-hosting.md#create-a-github-oauth-app) shows how to find it). The first
apply runs a placeholder image; Terraform ignores the image from then on, because deploys own it.

**6. Store the client secret.** Read it without echo, so it ends up neither on screen nor in your
shell history, and without a trailing newline, which would become part of the secret:

```sh
read -rs secret && printf '%s' "$secret" | \
  gcloud secrets versions add github-client-secret --data-file=- --project PROJECT_ID
```

**7. Point the domain.** Create the records from `terraform output dns_records` at your DNS
provider. Firebase verifies the domain and issues a certificate, which can take up to about an
hour. Sign-in only works on `domain`, because an OAuth app has one callback URL.

**8. Deploy once by hand.** This builds and pushes the image, rolls out the service and the backup
job, then publishes the dashboard:

```sh
gcloud auth configure-docker europe-north1-docker.pkg.dev   # once; use your region
make deploy PROJECT=PROJECT_ID
```

`make deploy` refuses unless the tree is clean, you are on `main` and `main` matches `origin/main`
(`FORCE=1` skips those checks for an emergency), and it runs the quality gate first. If you change
`region` or `service_name`, pass `REGION=` and `SERVICE=` too, and change the `/api/**` rewrite in
[`apps/web/firebase.json`](../../apps/web/firebase.json), which names them.

**9. Verify.**

```sh
curl -s -o /dev/null -w '%{http_code}\n' https://DOMAIN/api/auth/me   # 401: the API is up
curl -sI https://DOMAIN/api/script.js | head -1                       # 200
```

Then sign in at `https://DOMAIN`, add a site and embed the script. Check `proxy_hops`: Firebase
Hosting in front of Cloud Run adds two proxies, so the default is 2. The server takes the
visitor's address from `X-Forwarded-For`, counting `proxy_hops` entries from the right; a wrong
value makes it read a proxy's address, or one the client can forge. Visit a tracked site yourself
and check that the realtime view shows your own country. If it does not, see
[Wrong countries or every visitor looks the same](#wrong-countries-or-every-visitor-looks-the-same).

**10. Protect the data.** Once the service has data, set `require_replica = true` and apply. From
then on an instance with an empty replica refuses to start, and the backup job fails on one,
instead of both quietly starting over with nothing. Set `alert_email` too.

**11. Deploy from GitHub Actions (optional).** Set `github_repository = "owner/name"` and
`github_repository_id` to its numeric id (`gh api repos/OWNER/NAME --jq .id`), and apply.
This creates the identity pool and the `analytics-deploy` account. Create a `production`
environment in the repository that only `main` may deploy to.
Then set the repository variables that [`deploy.yml`](../../.github/workflows/deploy.yml) reads:
`GCP_PROJECT_ID`, `GCP_REGION`, `GCP_SERVICE`, `GCP_WORKLOAD_IDENTITY_PROVIDER` and
`GCP_DEPLOY_SERVICE_ACCOUNT` (and `GCP_DEMO_SERVICE`, step 12), and `SITE_URL`, the dashboard's
address, which makes a shared link to the landing page show its picture and gives the page its
canonical link, and `LANDING_PAGE`, from the Terraform variable `landing_page`; all from
`terraform output github_deploy_variables`. Run the snippet below again when one of them changes: the
workflow builds the dashboard with them. No secrets are needed. A
renamed service or another region also needs the `/api/**` rewrite in `apps/web/firebase.json`
changed, as in step 8, or the dashboard's API calls go to the old service.

```sh
terraform output -json github_deploy_variables |
  jq -r 'to_entries[] | "\(.key) \(.value)"' |
  while read -r name value; do gh variable set "$name" --body "$value"; done
```

Without `GCP_PROJECT_ID` the workflow skips itself, so forks are not affected.

**12. The public demo (optional).** A read-only dashboard with two made-up sites, open to anyone
without sign-in, on its own Cloud Run service with nothing of production's: no bucket, no secret,
and a service account without any role ([`demo.tf`](terraform/main/demo.tf)). Its image carries
the database, seeded while the image is built by the same commit's code (`--target demo` in the
[Dockerfile](../docker/Dockerfile)), so every deploy brings a fresh year back and a year ahead of
that deploy, and the server refuses a file that does not match its own migrations.

1. The Cloud Run domain mapping only accepts a domain that the account running Terraform has
   verified: `gcloud domains verify mlz.no` opens Search Console.
2. Set `demo_domain = "demo.analytics.mlz.no"` and apply. This also sets `DEMO_URL`, so the landing page,
   when it is on (`landing_page`), links to the demo.
3. Set `GCP_DEMO_SERVICE` from `terraform output github_deploy_variables` (the snippet above),
   and deploy: merge to `main`, or `make deploy-demo PROJECT=PROJECT_ID DEMO_SERVICE=analytics-demo`.
4. Create the records from `terraform output demo_dns_records` at your DNS provider (run
   `terraform apply` again if it is empty). The certificate can take up to about an hour.
5. To count visits, create two sites in the dashboard, one with `domain` and one with
   `demo_domain` as their domain, and set `landing_tracker_site_id` and `demo_tracker_site_id`
   to their ids. The signed-in dashboard is never tracked.

`make docker-demo && deploy/docker/test-demo.sh` builds and checks the demo's image locally; CI
does the same on every pull request.

## How deploys happen

Every merge to `main` deploys itself. When CI passes on a push to `main`,
[`deploy.yml`](../../.github/workflows/deploy.yml) checks that the commit is still the head of
`main` (so a slow run never rolls production back; a run for an older commit ends green with a
notice and deploys nothing, because the newer commit deploys in its own run) and builds the dashboard in a job that can
get no credentials, because `bun install` and the Vite build run third-party code. The deploy job
then signs in to Google Cloud through Workload Identity Federation and runs `make deploy-server`
and then `make publish-web`, which publishes that build with the firebase-tools from `bun.lock`.
The server goes first, so a new dashboard never goes live before the API it needs. With `GCP_DEMO_SERVICE` set,
`make deploy-demo` comes last: it builds the demo's image, seeding a fresh database for this
release, and rolls it out; a failure there leaves production as it is. Google Cloud only
accepts tokens from `deploy.yml` in this repository's `production` environment on
`refs/heads/main`, checked by the repository's numeric id as well as its name, so pull requests
and other workflows never get deploy credentials. Deploys share one concurrency group and never overlap.

`make deploy PROJECT=PROJECT_ID` is the manual fallback, for example when GitHub Actions is down.

> [!WARNING]
> Never run `make deploy` while a Deploy run is in progress. Two rollouts at once race each other,
> and the one that finishes last decides which image serves.

### How a deploy hands over the database

Cloud Run starts the new revision while the old one still serves, and a burst of requests on a
cold start can briefly start a second instance despite `max_instance_count = 1`. Two instances
writing the same replica lose events and break Litestream's compaction, so the service runs with
`REPLICA_LEASE=1`: the instances take turns through a lease object next to the replica,
`gs://PROJECT_ID-db/<replica_path>.lease` ([how the lease works](../../docs/how-it-works.md#the-replica-lease)).

1. The new instance asks for the lease (`replica lease: asked the instance holding it to hand
   over`) and waits. It has not restored anything yet.
2. Within 2 seconds the old instance stops taking requests, waits for its last writes to reach the
   replica, and releases the lease (`replica lease released`). If it sits idle without CPU, it
   cannot answer; its lease then runs out within 30 seconds and the new instance takes it.
3. The new instance takes the lease (`replica lease taken`), restores and starts. The startup probe
   allows about 90 seconds for all of this.

The price is a short gap in every deploy, usually 5 to 15 seconds, in which requests to the old
revision get `503` with `Retry-After` or wait for a cold start. The tracking script does not
retry, so page views in that gap are not counted; before, they were accepted and some were then
lost without a trace. An instance that crashed holding the lease delays the next start by up to
about 35 seconds.

- **Rolling back** to an older revision works the same way, except that the older revision cannot
  ask for a handover: it waits until the newer instance stops or its lease runs out, at most about
  35 seconds once the newer one has no traffic.
- **Revisions named with `--revision-suffix`** carry no number and never ask for a handover; they
  wait in the same way.
- **The lease object** is a few hundred bytes of JSON. Do not delete it while the service runs:
  the instance holding it would stop, and the next one take a fresh lease.

Terraform is never run by CI. Run `terraform plan` and `terraform apply` by hand in
`deploy/gcp/terraform/main` when you change a variable. Applying rolls out a new revision with the
same image.

## Terraform variables

Every variable of the main stack ([`variables.tf`](terraform/main/variables.tf)). Copy
[`terraform.tfvars.example`](terraform/main/terraform.tfvars.example) to start.

| Variable | Default | What it is for |
|---|---|---|
| `project_id` | (required) | The project the bootstrap stack created. |
| `region` | `europe-north1` | Cloud Run, Artifact Registry and the buckets. |
| `scheduler_region` | `europe-west1` | Cloud Scheduler for the backups; it is not offered in every region. The job still runs in `region`. |
| `service_name` | `analytics` | Cloud Run service name. Also in `apps/web/firebase.json`. |
| `domain` | `""` | Custom domain for the dashboard and tracking. Empty means only `PROJECT_ID.web.app`. Becomes `PUBLIC_URL`. |
| `extra_domains` | `[]` | More hostnames for the same site, such as a short host for the script. No redirect, because a redirect breaks `POST /api/event`. |
| `tracker_origin` | `""` | The origin in the dashboard's tracking snippet (`TRACKER_ORIGIN`), such as `https://t.example.com` for a host in `extra_domains`. Empty means the address the dashboard is opened on. |
| `github_client_id` | `""` | The OAuth app's client id. The secret goes in Secret Manager. |
| `allowed_github_users` | `[]` | Who may sign in, each `"login:id"`. |
| `retention_days` | `0` | Delete events older than this. 0 keeps them forever. |
| `proxy_hops` | `2` | Trusted proxies in front of the server (`PROXY_HOPS`). The service's own `run.app` address skips Firebase Hosting and stays public, because Hosting needs it, so a client there can pick the address used for its visitor id and country. The limit on Cloud Run's own hop still applies ([self-hosting](../../docs/self-hosting.md#put-it-behind-https)). |
| `ingest_rate_limit` | `50` | Events per second across all clients. The excess gets 503. |
| `max_database_mb` | `200` | Pause ingestion above this size. The disk is in the instance's 512 MiB of memory, so the limit is 1 to 350. |
| `replica_path` | `analytics` | Path of the replica in `PROJECT_ID-db`. Change it only to restore. |
| `require_replica` | `false` | Refuse to start from, or back up, an empty replica. Set `true` once there is data. |
| `log_level` | `info` | `debug` also logs every rejected event; use it while debugging. |
| `alert_email` | `""` | Where alerts go. Empty turns alerting off. |
| `backup_hourly_retention_days` | `3` | Days to keep `hourly/` backups. |
| `backup_daily_retention_days` | `90` | Days to keep `daily/` backups. |
| `github_repository` | `""` | `owner/name` allowed to deploy through Workload Identity Federation. Empty means only `make deploy`. |
| `github_repository_id` | `""` | The repository's numeric id, required with `github_repository`: `gh api repos/OWNER/NAME --jq .id`. A repository that takes over the name later cannot deploy. |
| `landing_page` | `false` | Show the landing page at `/` instead of a sign-in page (`LANDING_PAGE`). Copy `github_deploy_variables` to the repository and deploy after changing it (step 11). |
| `demo_domain` | `""` | The public demo's domain, verified in Search Console first (step 12). Empty means no demo. Also becomes `DEMO_URL`. |
| `landing_tracker_site_id` | `""` | The site, in this instance, that counts the landing page (`TRACKER_SITE_ID`). Empty means not tracked. |
| `demo_tracker_site_id` | `""` | The site that counts the demo. Needs `demo_domain`. |
| `offsite_backup_project` | `""` | An existing, separate project for the off-site copy. Empty turns it off. |
| `offsite_backup_location` | `""` | Its location, such as `europe-west4`. Must differ from `region`. |
| `offsite_backup_retention_days` | `90` | Days each off-site file is kept and cannot be deleted. |
| `offsite_backup_locked` | `false` | Lock that retention with Bucket Lock. Irreversible. |

The environment variables these become are described in
[configuration](../../docs/reference/configuration.md).

## Backups

There are three copies, each guarding against a different loss.

| Copy | Where | Written | Kept | Protects against |
|---|---|---|---|---|
| Litestream replica | `gs://PROJECT_ID-db/analytics` | every change, within a second | as long as the service runs | losing the instance (every cold start restores from it) |
| Standalone backups | `gs://PROJECT_ID-backups/hourly/` and `daily/` | at minute 17 of every hour, and at 03:43 UTC | 3 and 90 days | a damaged or deleted replica |
| Off-site copy | `gs://PROJECT_ID-backups-offsite/daily/` in another project | with the daily backup | 90 days, cannot be deleted earlier | losing the project or the region |

An event is answered only after the server has asked Litestream to replicate it and waited up to
two seconds ([`internal/replica`](../../apps/server/internal/replica/replica.go)), so an accepted
event is almost always in the bucket already. The backup job never touches the running service: it
restores the replica into its own memory, runs `analytics db check` on the result, gzips it and
uploads it ([`backup.sh`](../docker/backup.sh)). It may only add files, never overwrite or delete
them, so a compromised job cannot destroy old backups. A backup file restores with `gunzip`.

The off-site bucket has a retention policy, so nobody can delete a file early. With
`offsite_backup_locked = false` a project owner can still remove the policy first; locking prevents
that, and cannot be undone. Turn the copy on by creating the second project, setting
`offsite_backup_project` and `offsite_backup_location`, applying, and running the daily backup by
hand to check that a file arrives:

```sh
gcloud run jobs execute analytics-backup --args daily --region REGION --project PROJECT_ID --wait
gcloud storage ls gs://PROJECT_ID-backups-offsite/daily/
```

Restoring is in the runbook:
[Restore the database from a backup](#restore-the-database-from-a-backup).

## Monitoring

`terraform output dashboard_url` opens the operations dashboard, and `terraform output logs_url`
opens the server's warnings and errors. With `alert_email` set, these alerts email you:

| Alert | Fires when | What to do |
|---|---|---|
| Memory above 80 % | p99 memory over 80 % for 5 minutes | [A flood of events](#a-flood-of-events) |
| Shedding load (503) | more than one 503 a second for 5 minutes | [A flood of events](#a-flood-of-events), or [the size guard](#the-database-size-guard-paused-ingestion) |
| Backup job failed | a backup execution failed | [A backup failed or did not run](#a-backup-failed-or-did-not-run) |
| No successful backup for 2 hours | no successful execution in 2 hours | [A backup failed or did not run](#a-backup-failed-or-did-not-run) |
| `DOMAIN` is down | the uptime check on `/api/auth/me` (expects 401) fails from two or more regions for 10 minutes; only with `domain` | [The service is down](#the-service-is-down) |
| Litestream reported a problem | Litestream logs an error, or an instance started without finding a backup | [Litestream compaction fails](#litestream-compaction-fails), or [Restore the database from a backup](#restore-the-database-from-a-backup) |
| Server logged an error | any server log line at `ERROR`; at most one email an hour | read the line in `logs_url`; it often names one of the cases below |

### Logs

Cloud Logging keeps the logs of both Cloud Run services, the backup job and the scheduler for 30
days, in the project's `_Default` bucket. They hold what the server and Litestream write, which
never includes an IP address or a user agent ([privacy](../../docs/privacy.md#logs)).

Cloud Run also writes a request log of its own (`run.googleapis.com/requests`) for every request,
with the client's IP address and full user agent. The exclusion in
[`main/logging.tf`](terraform/main/logging.tf) drops it for `analytics` and `analytics-demo`
before it is stored. Requests, status codes and latency still reach the dashboard and the alerts,
because those come from Cloud Run's metrics, not from the log. What is lost is one log line per
request in Logs Explorer; use the dashboard's request and latency charts instead.

Firebase Hosting, in front, writes no logs to the project unless its Cloud Logging integration is
turned on in the Firebase console; this setup does not turn it on.

## Runbook

Commands use `PROJECT_ID`, `REGION` (default `europe-north1`) and `DOMAIN` from your
`terraform.tfvars`. Read logs with
`gcloud run services logs read analytics --region REGION --project PROJECT_ID --limit 100`.

### Restore the database from a backup

**Symptom:** an empty dashboard, an instance that refuses to start because the replica is empty,
a backup that fails with "the replica is empty", or the Litestream alert saying no backup was
found. **Cause:** the replica was lost or damaged. Litestream must be installed locally.

1. Stop deploying. Every new revision restores from the replica, so it would start from the same
   bad state.
2. Pick the newest good file:
   `gcloud storage ls gs://PROJECT_ID-backups/hourly/ gs://PROJECT_ID-backups/daily/`. If this
   project cannot be trusted, use the off-site bucket instead.
3. Fetch and check it:
   ```sh
   gcloud storage cp gs://PROJECT_ID-backups/daily/FILE.db.gz . && gunzip FILE.db.gz
   go run ./apps/server/cmd/analytics db check -path FILE.db
   ```
4. Seed a new replica path from it, so nothing old is restored over it:
   ```sh
   litestream replicate FILE.db gs://PROJECT_ID-db/analytics-YYYYMMDD
   ```
   Wait until `gcloud storage ls -r gs://PROJECT_ID-db/analytics-YYYYMMDD` lists files, then stop
   it with Ctrl+C.
5. Set `replica_path = "analytics-YYYYMMDD"` and run `terraform apply`. The new revision and the
   backup job restore from the new path; no image build is needed.
6. Run a backup by hand and check that the dashboard shows data. Delete the old path after a day.

> [!WARNING]
> Stop the local `litestream replicate` before you apply. If it still runs when the service
> starts, two processes replicate to the same path and the replica breaks
> ([Litestream compaction fails](#litestream-compaction-fails)).

Events between the backup file and the restore are lost.

### Litestream compaction fails

**Symptom:** the Litestream alert, and `compaction failed ... non-contiguous transaction ids` in
the log at every compaction of the next level (levels run every 5 minutes, hour and 6 hours,
[`litestream.yml`](../docker/litestream.yml)). **Cause:** two processes replicated to the same path at
once: a local `litestream replicate` during a restore, a service running without `REPLICA_LEASE=1`,
or one of the rare cases the [lease](../../docs/how-it-works.md#the-replica-lease) cannot prevent,
such as Litestream compacting on an instance that wakes up after losing the lease. One level now
has overlapping files. Restores and backups still work; the higher levels stop advancing.

1. Find the overlap (read-only): `scripts/check-replica.sh gs://PROJECT_ID-db/analytics`.
2. Take a backup now and check it, so you know the restore is sound:
   `gcloud run jobs execute analytics-backup --args daily --region REGION --project PROJECT_ID --wait`,
   then fetch the newest `daily/` file and run `analytics db check` on it.
3. Copy the replica, because the bucket has no versioning:
   `gcloud storage cp -r gs://PROJECT_ID-db/analytics ./replica-copy`.
4. If the script reports no gap, delete the files it lists with `gcloud storage rm`, and run it
   again until it prints `ok`. A file of 191 bytes holds no page changes, so dropping it loses
   nothing.
5. At the next compaction of that level the log shows `compaction complete` and the alert stops.

Doing nothing also works in the end: Litestream ages out the overlapping files after a few days,
and the alert emails at most once an hour until then.

### A flood of events

**Symptom:** the memory or 503 alert, or a spike on one page, referrer or country. **Cause:**
spam or a bot. The server's rate limits absorb it, and the instance cap limits the bill.

1. Use the dashboard's filters to isolate the junk and count it.
2. Delete it with `POST /api/sites/{id}/purge` and a narrow time window while signed in
   ([API](../../docs/reference/api.md#deleting-events)). Purging cannot be undone.
3. If it keeps coming, lower `ingest_rate_limit` and apply.

### The database size guard paused ingestion

**Symptom:** 503s, the error alert, and `database is over MAX_DATABASE_MB; ingestion paused` in
the log. **Cause:** the used size of the database passed `max_database_mb`. The server checks it
at most every 30 seconds ([`sizeguard.go`](../../apps/server/internal/server/sizeguard.go)),
because on Cloud Run the database's disk is the instance's 512 MiB of memory.
Dashboards keep working; new events are refused.

1. If a flood caused it, purge the junk as in [A flood of events](#a-flood-of-events). Ingestion
   resumes on its own within 30 seconds of the size dropping.
2. If it is real growth, set `retention_days`, or raise the memory in `run.tf` before raising
   `max_database_mb`.

### A backup failed or did not run

**Symptom:** one of the backup alerts. Read the job's logs in Cloud Run, Jobs.

| Message or situation | Cause | What to do |
|---|---|---|
| Fails right after the first `terraform apply` | the job still has the placeholder image | deploy once |
| `the replica is empty but BACKUP_EXPECT_DATA=1` | the replica lost its data | [Restore the database from a backup](#restore-the-database-from-a-backup) |
| `restored database failed the integrity check` | the replica holds a damaged database; nothing was uploaded | restore from the newest existing file |
| Daily run fails after `wrote daily/...` | the off-site upload failed | check that the off-site bucket exists and `terraform plan` shows no drift |
| No execution at all | the schedule cannot start the job | check `resource.type="cloud_scheduler_job"` in Logs Explorer |

Run a backup by hand at any time:

```sh
gcloud run jobs execute analytics-backup --args hourly --region REGION --project PROJECT_ID
```

### The service is down

1. `curl -s -o /dev/null -w '%{http_code}\n' https://DOMAIN/api/auth/me` should print 401.
2. Read the startup logs: Litestream restores, then the server starts. A revision that fails its
   startup probe never gets traffic, so the previous one keeps serving.
3. Check memory and instances on the operations dashboard.
4. A start that logs `replica lease: waiting for another instance to release it` for more than a
   minute waits for an instance that holds the lease and does not hand it over. The log line names
   its revision (`holder_revision`). Find it with `gcloud run revisions list`; once that revision
   has no traffic, its instance stops and the lease runs out. Read the lease with
   `gcloud storage cat gs://PROJECT_ID-db/analytics.lease`.

`/healthz` answers 404 on the `run.app` URL, because Cloud Run reserves paths ending in `z` there.
The probes inside the container still work.

### Sign-in fails

The dashboard shows the reason from `?auth_error=`:

| Error | Cause | What to do |
|---|---|---|
| `redirect_uri` mismatch at GitHub | the OAuth app's callback URL is not `https://DOMAIN/api/auth/github/callback` | fix it in GitHub; sign in on `DOMAIN`, not an extra domain |
| `not_allowed` | the login is not in `allowed_github_users`, or a first sign-in lacks the `:id` | add `"login:id"` and apply |
| `conflict` | the login is bound to a different GitHub account | check the id in `allowed_github_users` |
| `state` | the sign-in took too long, or its cookie was lost | start again |
| `failed` | GitHub or the server failed, often a wrong client secret | check the logs; store the secret again (setup step 6) and deploy |

### Events are rejected

Set `log_level = "debug"` and apply to see every rejected event; each log line `event rejected`
names a `reason`, the Origin's hostname and the site id, never the IP address.

| Reason | Cause | What to do |
|---|---|---|
| `unknown site` | the `data-site` value is not a site in the dashboard | copy the snippet from the dashboard again |
| `origin does not match the site's domain` | the page is on a host that is not the site's domain or a subdomain of it | fix the site's domain in the dashboard |
| `page url does not match the site's domain` | the same, for the page URL in the event | as above |
| `missing origin` | not sent by a browser | expected for scripts and bots |

Set `log_level` back to `info` afterwards.

### Wrong countries or every visitor looks the same

**Cause:** `proxy_hops` does not match the proxies in front of the server, so the server reads a
proxy's address instead of the visitor's. It also weakens the per-client rate limits. Set it to the
number of proxies (2 for Firebase Hosting and Cloud Run), apply, and check your own visit again.

### A deploy failed

Open the run under Actions, Deploy. The failed step tells you how far it got.

| Failed at | State of production | What to do |
|---|---|---|
| Authenticate to Google Cloud, or `unauthorized_client` at the first push | unchanged | `github_repository` and `github_repository_id` must match the repository exactly, and the run must be `deploy.yml` in `production` on `main`; compare `terraform output github_deploy_variables` with `gh variable list` |
| Server to Cloud Run | the previous revision keeps serving | fix and merge, or re-run the job for a passing hiccup |
| Dashboard to Firebase Hosting | new server, previous dashboard; safe | re-run the job; a 403 names a role missing in `deploy.tf` |

A green run whose later steps are skipped, with the notice `main moved past ...`, is not a
failure: main had a newer commit, and that commit deploys in its own run.

If a new revision is broken and did not migrate the database, send traffic back while you fix it:

```sh
gcloud run revisions list --service analytics --region REGION --project PROJECT_ID
gcloud run services update-traffic analytics --to-revisions PREVIOUS=100 --region REGION --project PROJECT_ID
```

Traffic then stays pinned; undo it with `--to-latest` once the fix is live. Images exist for 7
days, so roll back within that window. If the revision migrated the database, an older binary
refuses to start on it; see upgrading in [self-hosting](../../docs/self-hosting.md#upgrading).
