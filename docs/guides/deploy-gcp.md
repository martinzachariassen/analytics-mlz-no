# Deploying to Google Cloud

> **TL;DR** — Two Terraform stacks (`bootstrap`, then `main`), one secret, DNS records, then
> `make deploy` once. After that, every merge to `main` deploys itself through GitHub Actions
> (optional; `make deploy` keeps working). You end up with the dashboard on Firebase Hosting, the API on one Cloud Run
> instance, and SQLite replicated to GCS. It costs well under $1 a month for personal traffic.
> Time: about an hour, mostly waiting for DNS and certificates.

**Read this if:** you want the same production setup as `analytics.mlz.no`. Self-hosting without
GCP? See [self-hosting.md](self-hosting.md). Day-to-day operations after the deploy are in the
[runbook](../operations/runbook.md).

```mermaid
flowchart LR
  browser[Visitor's browser] -->|script.js, POST /api/event| fh[Firebase Hosting<br/>analytics.example.com]
  you[You] -->|dashboard| fh
  fh -->|"/api/** rewrite"| run[Cloud Run<br/>1 instance, SQLite]
  run -->|Litestream| db[(GCS bucket<br/>project-db)]
  job[Cloud Run Job<br/>analytics-backup] -->|hourly + daily| bk[(GCS bucket<br/>project-backups)]
  job -.->|daily, optional| off[(GCS bucket in another project<br/>project-backups-offsite)]
  db --> job
```

The dashboard runs on Firebase Hosting, and Firebase rewrites `/api/**` to a single Cloud Run
instance, so the dashboard, API and tracking script share one origin. The server image also
carries the dashboard (for self-hosting without a CDN); behind Firebase it goes unused, since
Firebase answers file requests itself. SQLite lives on the instance
and Litestream replicates it to a GCS bucket. The reasons are in [decisions.md](../decisions.md).

For personal traffic this stays inside the free tiers. The only steady cost is Litestream's
Class A operations on GCS: not its uploads, which only happen when the database changes, but the
lists it runs before each compaction and L0 retention check. With the intervals in
`deploy/docker/litestream.yml` that is well under a dollar a month; Litestream's defaults list about
8 times a minute, around $1.30 a month. The hourly and daily backups add a few cents, and so
does the optional [off-site copy](#off-site-backup-copy). Each event waits for its upload to the
replica before it is answered, which adds a fraction of a second of billed request time per event;
that uses free tier too, and the number of uploads stays about the same, because events that
arrive together share one.

## Prerequisites

- `gcloud`, signed in as an account that can create projects and use a billing account:
  `gcloud auth login && gcloud auth application-default login`
- Terraform ≥ 1.9, Docker with `buildx`, and Bun for the dashboard build (`mise install && bun install` gives you the pinned Terraform and Bun, plus the Firebase CLI as a dev dependency). Sign in to Firebase once with `bunx firebase-tools login`
- A domain whose DNS you control, e.g. `analytics.example.com`. Optionally a second, short host for the tracking script (see [Extra domains](#extra-domains))
- A **GitHub OAuth App** (Settings → Developer settings → OAuth Apps):
  - Homepage URL: `https://<domain>`
  - Authorization callback URL: `https://<domain>/api/auth/github/callback` (must match exactly)

## 1. Bootstrap: project, APIs, state bucket, budget

`deploy/gcp/terraform/bootstrap` creates the GCP project, links billing, enables the APIs, creates the bucket for Terraform state and sets a monthly budget alert. It uses local state.

```sh
cd deploy/gcp/terraform/bootstrap
cat > terraform.tfvars <<'EOF'
project_id      = "my-analytics"          # globally unique
billing_account = "012345-6789AB-CDEF01"  # gcloud billing accounts list
budget_currency = "USD"                   # must match the billing account's currency
monthly_budget  = 5
EOF
terraform init
terraform apply
```

The project has `deletion_policy = "PREVENT"`. To delete it, change that first.

**Move the bootstrap state off your machine.** The state starts out local, and it is the only
record of the project, billing link and budget. After the first `apply`, copy it into the state
bucket (the `main` stack keeps its state there under `main/`; this one goes under `bootstrap/`):

```sh
cp terraform.tfstate ~/terraform.tfstate.bootstrap-backup   # safety copy first
cp backend.tf.example backend.tf
terraform init -migrate-state -backend-config=bucket=<project_id>-tfstate
terraform plan   # must say: No changes
```

`backend.tf` is git-ignored on purpose: on a first run the bucket does not exist yet, so a committed
`gcs` backend would break `terraform init` for everyone else. On another machine, copy
`backend.tf.example` to `backend.tf` and run
`terraform init -backend-config=bucket=<project_id>-tfstate`. Delete the local `terraform.tfstate*`
files once `gcloud storage ls gs://<project_id>-tfstate/bootstrap/` shows the state.

## 2. Main: Cloud Run, database bucket, secret, Firebase Hosting

```sh
cd deploy/gcp/terraform/main
cp terraform.tfvars.example terraform.tfvars   # set project_id, domain, extra_domains (optional), github_client_id, allowed_github_users (each `username:id`, the numeric GitHub id; see [self-hosting](self-hosting.md#3-dashboard-sign-in-github))
terraform init -backend-config=bucket=<project_id>-tfstate
terraform apply
```

The first apply deploys a placeholder image. The first deploy replaces it, and Terraform ignores image changes from then on.

Outputs:

| Output | Use |
|---|---|
| `public_url` | Dashboard URL. The OAuth callback is `<public_url>/api/auth/github/callback`. |
| `dns_records` | Records to create for `domain` and `extra_domains` (usually one CNAME each to `<site>.web.app`). |
| `image_repo` | Where deploys push images. |
| `github_deploy_variables` | Repository variables for the Deploy workflow (with `github_repository` set, [step 5](#deploy-on-merge-to-main-github-actions)). |
| `cloud_run_url` | The service's own `run.app` URL (Firebase Hosting proxies to it), for debugging. |
| `firebase_site`, `firebase_default_url` | The Hosting site and its `web.app` URL. |
| `dashboard_url`, `logs_url` | The operations dashboard and the warnings/errors log query. |

Show them again at any time with `terraform output`.

## 3. GitHub client secret

Terraform creates the secret with a placeholder, so the real value never ends up in Terraform state. Add it with a hidden prompt (macOS):

```sh
osascript -e 'text returned of (display dialog "GitHub client secret" default answer "" with hidden answer)' \
  | tr -d '\r\n' \
  | gcloud secrets versions add github-client-secret --data-file=- --project <project_id>
```

On other systems, run `gcloud secrets versions add github-client-secret --data-file=- --project <project_id>` in a terminal, paste the secret and press Ctrl-D.

Avoid a trailing newline, because it becomes part of the secret. Cloud Run reads `latest`, so the new version is used from the next deploy or cold start.

To rotate the secret later, see the [runbook](../operations/runbook.md#rotate-the-github-client-secret).

## 4. DNS

Create the records from `terraform output dns_records` at your DNS provider. Firebase verifies the domain and issues a TLS certificate on its own, which usually takes from a few minutes up to about an hour. Until then, the dashboard is reachable at `https://<site>.web.app`, but sign-in only works on the domain configured in the OAuth App.

### Extra domains

`extra_domains` serves the same site on more hostnames, for example a short, neutral host for the
tracking script next to a readable dashboard host:

```hcl
domain        = "analytics.example.com"   # dashboard, sign-in, PUBLIC_URL
extra_domains = ["t.example.com"]         # same content, script and events
```

Ad blockers often filter hostnames that contain "analytics", so sites may load
`https://t.example.com/api/script.js` instead. Do not redirect one host to the other: a redirect
breaks `POST /api/event` and `sendBeacon`. Sign-in only works on `domain`, because a GitHub OAuth App
has one callback URL; the sign-in buttons therefore always start on `PUBLIC_URL`, so signing in from
the dashboard on `t.example.com` or `<site>.web.app` ends on `domain`. Add one CNAME per host from `terraform output dns_records`.

To make the dashboard's "Tracking code" page hand out the short host, build it with
`TRACKER_ORIGIN`: `make deploy-web TRACKER_ORIGIN=https://t.example.com` (it becomes
`VITE_TRACKER_ORIGIN` for Vite), or the `TRACKER_ORIGIN` repository variable for the Deploy
workflow. Without it the snippet uses the dashboard's own origin.

**Moving an existing domain.** If the host you used as `domain` before becomes an extra domain, move
it in state first so Terraform does not destroy and re-issue its certificate:

```sh
terraform state mv 'google_firebase_hosting_custom_domain.this[0]' 'google_firebase_hosting_custom_domain.extra["t.example.com"]'
terraform plan   # should only add the new primary domain and update the service
```

## 5. Deploy

Deploy once by hand, then (optionally) let GitHub Actions deploy every merge to `main`.

```sh
gcloud auth configure-docker <region>-docker.pkg.dev   # once
make deploy                                            # or: make deploy-server / make deploy-web
```

- `deploy` (and `deploy-server` or `deploy-web` on their own) runs the quality gate once
  (`scripts/verify.sh lint go tracker web`: the end-to-end and infra groups are left to CI), and refuses to continue unless the working tree is clean (untracked
  files included), on `main` and identical to `origin/main` (it fetches to compare, so it needs
  the network). `FORCE=1 make deploy` skips those three checks for an emergency fix; the quality
  gate still runs.
- `deploy-server` builds a `linux/amd64` image, pushes it as `server:<git sha>` (with `-dirty` for
  uncommitted or untracked changes) and rolls out a new Cloud Run revision and backup job image.
- `deploy-web` builds `apps/web/dist` and publishes it to Firebase Hosting. Server first, then
  web, so a new dashboard never goes live before the API it needs.

Override `PROJECT`, `REGION` or `SERVICE` on the command line if yours differ. `SERVICE` and
`REGION` are also written into `apps/web/firebase.json` (the `/api/**` rewrite); change both.

### Deploy on merge to main (GitHub Actions)

`.github/workflows/deploy.yml` runs when CI has passed on a push to `main` and calls the same
`make deploy-server` and `make deploy-web` (without repeating the quality gate CI just ran). It
signs in to GCP through Workload Identity Federation, so no service account key exists anywhere.

1. Add your repository to `terraform.tfvars` and apply. This creates a `github` identity pool, an
   `analytics-deploy` service account with only the roles a deploy needs, and the APIs behind them:

   ```hcl
   github_repository = "you/analytics"
   ```

2. Create the `production` environment (deploys from `main` only):
   `scripts/github-settings.sh` does it for this repository. Elsewhere, create it under
   **Settings → Environments** with a deployment branch rule for `main`.
3. Set the repository variables from `terraform output github_deploy_variables`, plus
   `TRACKER_ORIGIN` if you use one ([step 4](#4-dns)):

   ```sh
   terraform output -json github_deploy_variables |
     jq -r 'to_entries[] | "\(.key) \(.value)"' |
     while read -r name value; do gh variable set "$name" --body "$value"; done
   gh variable set TRACKER_ORIGIN --body https://t.example.com   # optional
   ```

The next merge to `main` deploys. Without `GCP_PROJECT_ID` the workflow skips itself, so forks
and clones are unaffected.

- **Only `main`, only after CI.** GCP accepts tokens only from this repository's `production`
  environment on `refs/heads/main`, and the environment only admits `main`. Pull requests never
  reach the workflow.
- **One at a time, newest wins.** Deploys share one concurrency group and never run in parallel.
  If two merges land close together, the older commit is skipped once `main` has moved on, so
  production never goes backwards.
- **Watching and rolling back.** The run shows under **Actions → Deploy** and in the environment's
  deployment history. A failed deploy leaves the previous revision serving; roll back as in the
  [runbook](../operations/runbook.md).
- **Do not run `make deploy` while a Deploy run is in progress**; the two do not share a lock.

After the first deploy has data, set `require_replica = true` in `terraform.tfvars` and apply.
From then on an instance refuses to start from an empty replica, and the backup job treats an
empty replica as a failure, so a lost replica becomes an alert instead of a quiet fresh start.
Leave it `false` for the very first deploy, when the replica is empty by design.

## 6. Verify

```sh
curl -s -o /dev/null -w '%{http_code}\n' https://<domain>/api/auth/me      # 401 = API reachable through Firebase
curl -sI https://<domain>/api/script.js | head -1                          # 200
gcloud run services logs read analytics --region <region> --project <project_id> --limit 30
```

The logs should show Litestream either restoring from the bucket or reporting "no backup found, starting fresh", followed by "replicating to".

Then sign in at `https://<domain>`, add a site and embed the tracking snippet shown in the dashboard. If you use an extra domain for the script, replace the host in the snippet with it.

**Check `PROXY_HOPS`.** Firebase Hosting → Cloud Run is expected to be 2. Visit a tracked site
yourself and check that the realtime view shows your country. If countries are wrong or every
visitor looks the same, follow the
[runbook](../operations/runbook.md#wrong-countries-or-every-visitor-looks-the-same).

<details>
<summary>Why the <code>run.app</code> URL stays public</summary>

The service must stay reachable on its `run.app` URL, because Firebase Hosting rewrites go through
it (disabling the default URL breaks them). A request sent there directly can forge
`X-Forwarded-For`. The server therefore also rate-limits by the address Cloud Run itself saw (the
rightmost entry), which cannot be forged.
</details>

**Abuse limits and alerts.** `ingest_rate_limit` (default 50 events/s) and `max_database_mb`
(default 200) bound how fast and how far a flood can grow the database, which on Cloud Run lives in
the instance's 512 MiB of memory. Set `alert_email` to be told about memory pressure, load
shedding, failed backups, server errors and (with `domain` set) downtime.

The backup job (`analytics-backup`) uses a placeholder image after the first `terraform apply`, so
it fails, and sends an alert, until the first deploy.

### Off-site backup copy

The replica and the backup files live in the same project and region. A compromised account, a
deleted project or a regional outage would take both. To keep a copy of every daily backup
somewhere else:

1. Create a separate project and link it to billing (the same billing account is fine):
   ```sh
   gcloud projects create <offsite_project_id>
   gcloud billing projects link <offsite_project_id> --billing-account <billing_account>
   gcloud services enable storage.googleapis.com --project <offsite_project_id>
   ```
2. Set it in `deploy/gcp/terraform/main/terraform.tfvars`, with a location other than `region`:
   ```hcl
   offsite_backup_project  = "<offsite_project_id>"
   offsite_backup_location = "europe-west4"
   ```
3. `terraform apply`. It creates `<project_id>-backups-offsite` (Coldline) in that project, gives
   the backup job's service account permission to add files there (not to read, overwrite or
   delete them) and passes the bucket to the job as `OFFSITE_BACKUP_BUCKET`.
4. Run the daily backup by hand and check that the file arrived:
   ```sh
   gcloud run jobs execute analytics-backup --args daily --region <region> --project <project_id> --wait
   gcloud storage ls gs://<project_id>-backups-offsite/daily/
   ```

Every file is kept `offsite_backup_retention_days` (90) and cannot be deleted before then, by the
job or by anyone else. A project owner can still remove that retention policy first, unless you
lock it:

> [!CAUTION]
> `offsite_backup_locked = true` locks the retention policy with Bucket Lock. That cannot be
> undone: the retention can never be shortened or removed, and the bucket can only be deleted
> once every file in it has expired. Apply it once the copies arrive as expected.

Locking is what protects the copy from a compromised account. Without it, the copy still
protects against a deleted project or bucket in the main project and a regional outage.

## After the deploy

Monitoring, logs, backups, restoring, secret rotation, spam clean-up and known trade-offs are in the
[runbook](../operations/runbook.md). `terraform output dashboard_url` and `terraform output logs_url`
open the operations dashboard and the log query; all outputs are listed under
[step 2](#2-main-cloud-run-database-bucket-secret-firebase-hosting).

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| `billingbudgets.googleapis.com API requires a quota project` | User credentials need a quota project. The bootstrap routes the budget through a provider with `billing_project` set. Re-run `apply` once the project exists. |
| `PERMISSION_DENIED … CONSUMER_INVALID` right after creating the project | Permissions on the new project are still propagating. Wait a minute and retry. |
| `go mod download` segfaults during `make deploy` on Apple Silicon | The Go toolchain crashes under amd64 emulation. The Dockerfile cross-compiles on the build platform (`--platform=$BUILDPLATFORM`). Make sure you're on the current Dockerfile. |
| The Deploy workflow fails with `unauthorized_client` or `Permission 'iam.serviceAccounts.getAccessToken' denied` (often only at the first `gcloud` or `docker push`, since the auth step itself does not mint a token) | The token did not match: the run is not in the `production` environment, not on `main`, or `github_repository` is spelled differently from the repository (owner and name, case included). Check `terraform output github_deploy_variables` against `gh variable list`. IAM changes can also take a few minutes to apply; re-run the failed job. |
| The Deploy workflow fails at "Dashboard to Firebase Hosting" with a 403 | A missing role on `analytics-deploy`; the error names the permission. Grant it in `deploy/gcp/terraform/main/deploy.tf` and apply. |
| `Secret Payload cannot be empty` | stdin wasn't a terminal (e.g. a non-interactive shell). Use the hidden-prompt command above. |
| Sign-in fails with `redirect_uri` mismatch | The OAuth App's callback URL must be exactly `https://<domain>/api/auth/github/callback`. |
| `Location 'europe-north1' is not a valid location` creating a Cloud Scheduler job | Cloud Scheduler is not available in every region. The backup schedules use `scheduler_region` (default `europe-west1`) and still trigger the job in `region`. |
| `/healthz` returns 404 on the `run.app` URL | Cloud Run reserves paths ending in `z` on its public URL. The in-container startup and liveness probes still work; from outside, use `/api/auth/me` (401) as the health signal, which is also what the uptime check does. |
| `terraform apply` fails creating `<project_id>-backups-offsite` with a 403 | The account running Terraform needs Storage Admin in `offsite_backup_project`, and the Cloud Storage API must be enabled there (step 1 of [Off-site backup copy](#off-site-backup-copy)). |
| The service starts but the dashboard is empty, and the log says "no backup found" | The replica is empty. With `require_replica = true` the instance would have refused to start; follow [Restore the database from a backup](../operations/runbook.md#restore-the-database-from-a-backup). |

## Next steps

- [Runbook](../operations/runbook.md): what to check now and when something goes wrong
- [Tracking your site](tracking.md)
- [Configuration](../reference/configuration.md)
