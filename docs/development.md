# Development

This page is for people who want to change the code: how to set up a machine, run the whole
thing locally with demo data, find your way around the repository, and get a change through the
checks. If you only want to run the analytics for your own sites, read
[self-hosting](self-hosting.md) instead. The code style rules are in
[CLAUDE.md](../CLAUDE.md); this page does not repeat them.

On this page:

- [First-time setup](#first-time-setup)
- [Running it locally](#running-it-locally)
- [The repository](#the-repository)
- [The checks](#the-checks)
- [Tests](#tests)
- [Working on the tracker](#working-on-the-tracker)
- [Working on the dashboard](#working-on-the-dashboard)
- [The load test](#the-load-test)
- [Cutting a release](#cutting-a-release)
- [Repository settings](#repository-settings)

## First-time setup

Every tool is pinned in [`mise.toml`](../mise.toml): Go, Bun, Node, Terraform, golangci-lint,
shellcheck, hadolint and actionlint. Pinning them means your machine, CI and the release
binaries use the same versions, so "green locally" means "green in CI". The Docker image pins its
own base images by digest, at the same Go and Bun versions: `scripts/verify.sh infra` fails when
they differ, so a Dependabot bump of a base image needs `mise.toml` bumped with it.

```sh
mise install    # the pinned tools
bun install     # JavaScript packages for apps/web and apps/tracker (one Bun workspace)
make dev        # everything running, with demo data
```

`bun install` also runs the root `prepare` script, which points `core.hooksPath` at
[`.githooks`](../.githooks/pre-commit). The pre-commit hook runs `bun run lint` (Biome and
gofmt), so a formatting slip is caught before it reaches CI. Docker is only needed to build the
image.

## Running it locally

`make dev` runs [`scripts/dev.sh`](../scripts/dev.sh). It builds the server once, seeds
`data/dev.db`, starts three processes, waits until each one answers, and prints what runs where.
Ctrl+C stops all three.

| What | Where | Notes |
|---|---|---|
| Dashboard | <http://localhost:5173> | Vite dev server; proxies `/api` to the API |
| API | `http://127.0.0.1:8080` | `analytics serve`; health check on `/healthz`, tracker on `/api/script.js` |
| Demo site | <http://localhost:8081> | A small page that loads the real tracker and sends events to the blog demo site |
| Landing page | <http://landing.localhost:5173> | The landing page while signed out, counted in "Landing page (local)" the way mlz.no counts analytics.mlz.no |

Everything binds to loopback, so nothing is reachable from the network. Sign-in is one click as
the user `dev`: `make dev` sets `DEV_LOGIN=1`. The server only accepts that with a `PUBLIC_URL`
on localhost and without GitHub sign-in configured, so it cannot be turned on by accident in
production ([configuration](reference/configuration.md#development-only)). Logs from the three processes are
prefixed `api`, `web` and `live`.

The data stays between runs. To start over with fresh data:

```sh
make dev-reset   # deletes data/dev.db; the next make dev seeds it again
```

To run the parts on their own: `make run` starts only the server on :8080, and `make dev-web`
only the dashboard on :5173.

### The public demo

`make demo` runs [`scripts/demo.sh`](../scripts/demo.sh): it builds the dashboard into the
server, seeds a fresh `data/demo.db` with `analytics seed -public` (about half a minute), and serves
it with `DEMO=1` on <http://demo.localhost:8082>. The file holds a year of traffic back and a year
ahead, and the server opens it immutable: nothing writes to it while the demo runs, yet Realtime has
visitors, because traffic ahead shows up as its time comes. It is the same read-only dashboard as the
hosted demo: no sign-in, two made-up sites, nothing can be changed
([configuration](reference/configuration.md#landing-page-and-public-demo)). It can run next to `make dev`,
and then its page views and clicks are counted in "Live demo (local)", the way
demo.analytics.mlz.no is counted in production. The landing page links to it.

The hosted demo is the same thing in an image: `make docker-demo` builds the server with a database
seeded during the build (`--target demo` in the [Dockerfile](../deploy/docker/Dockerfile)), and
[`deploy/docker/test-demo.sh`](../deploy/docker/test-demo.sh) checks it. Every deploy builds it
again, so the hosted demo always runs a year back and a year ahead of the last release
([deploy/gcp](../deploy/gcp/README.md)).

### The demo data

`analytics seed` ([`seed.go`](../apps/server/cmd/analytics/seed.go)) creates six demo sites
and fills three of them from [`internal/devdata`](../apps/server/internal/devdata/devdata.go) with a
fixed random seed, so two fresh seeds look the same. Then `seed -live` keeps adding visits, so
Realtime always has something to show.

| Site | Domain | What it is for |
|---|---|---|
| Fjord Labs Blog (demo) | `localhost` | Most features: about 80 visits a weekday over two years, and the target of the demo page on :8081 |
| Fjord Labs Docs (demo) | `docs.localhost` | A second traffic profile, a `search` event with many values, wildcard goals |
| Old Portfolio (demo) | `old.localhost` | Went quiet 45 days ago: a trend that stops, an empty Realtime |
| Side Project (demo) | `side.localhost` | No events at all: the "Waiting for the first event" screen |
| Landing page (local) | `landing.localhost` | Real page views and clicks from the landing page on <http://landing.localhost:5173> |
| Live demo (local) | `demo.localhost` | Real page views and clicks from `make demo`, while `make dev` runs |

A short tour of what to click:

| To see | Look at |
|---|---|
| Growth, quiet weekends, a July dip, a quiet Christmas | Overview, period "12 months", comparison "year" |
| A traffic spike (Hacker News on the blog, Reddit on the docs) | Overview, "Last 30 days", the insights |
| A weekly newsletter (Thursdays) and a payday sale (the 20th to the 24th) on the public demo's shop | Sources and Events on `coffeeroasts`, "Last month" |
| Visitors right now | Realtime on the blog or the docs |
| A long tail of pages, a unicode path, several hostnames | Pages; search for `sqlite`; the Hostnames tab |
| UTM campaigns (`autumn-launch`, `newsletter`, `linkedin`) | Sources, the UTM tabs |
| About 25 countries and some unknown ones | Locations and the world map |
| Unknown browsers and systems, a TV | Devices |
| Events with zero, one and two properties | Events; open `plan-selected` |
| A goal nobody reaches (`/pricing/enterprise`) | Overview, Goals card |
| A spam burst to remove (`/wp-login.php` and friends, three days ago) | Pages; then purge it, see below |
| CSV export | The "CSV" button on any report |

To try a purge on the spam burst:

```sh
DATABASE_PATH=data/dev.db go run ./apps/server/cmd/analytics sites list
DATABASE_PATH=data/dev.db go run ./apps/server/cmd/analytics events purge \
  -site <blog-id> -from <YYYY-MM-DD> -to <YYYY-MM-DD> -path /wp-login.php
```

The demo page on :8081 ([`devdata/demo`](../apps/server/internal/devdata/demo/index.html))
has one card per tracker feature: page views in a single-page app, attribute and JavaScript
events, outbound links, UTM links and a goal. It also previews the dashboard with sample data in
both themes. Use it to test the tracker by hand; the seeded data does not go through the script.

When you add a feature that needs data, add it in `devdata` and add a check to
`TestSeedCoverage` in [`devdata_test.go`](../apps/server/internal/devdata/devdata_test.go).
The e2e tests find sites by name, so a new demo site's name must not contain an existing one's.

## The repository

| Path | Holds |
|---|---|
| `apps/server/cmd/analytics` | The binary: `serve`, `sites`, `events`, `sessions`, `db`, `seed`, `version` ([CLI](reference/cli.md)) |
| `apps/server/cmd/loadtest` | The [load test](#the-load-test) |
| `apps/server/internal/api` | The signed-in dashboard API: sites, goals, statistics, CSV export |
| `apps/server/internal/auth` | GitHub sign-in, the dev sign-in and server-side sessions |
| `apps/server/internal/config` | Reads every environment variable; nothing else does |
| `apps/server/internal/devdata` | Synthetic traffic and the demo page for `make dev` |
| `apps/server/internal/geo` | IP address to country, from a DB-IP or MaxMind file |
| `apps/server/internal/httpx` | Client IP parsing, JSON bodies, per-IP rate limits |
| `apps/server/internal/ingest` | `POST /api/event`: validation, bot filter, rate limits |
| `apps/server/internal/replica` | Waits until Litestream has replicated an event before it is answered |
| `apps/server/internal/script` | Serves the embedded tracking script |
| `apps/server/internal/server` | Wires the routes, security headers and the database size guard |
| `apps/server/internal/store` | The SQLite database, its queries and its numbered migrations |
| `apps/server/internal/text` | Cleans strings from browsers before they are stored |
| `apps/server/internal/visitor` | The daily salt and the anonymous visitor hash |
| `apps/server/internal/web` | Serves the built dashboard from the binary |
| `apps/tracker` | The tracking script, built into `internal/script/script.js` |
| `apps/web` | The dashboard: React, Vite, Tailwind, shadcn/ui |
| `deploy/docker` | Image, Compose file, Litestream config, backup and restore tests |
| `deploy/gcp/terraform` | The Google Cloud setup behind mlz.no |
| `docs` | These pages |
| `scripts` | `dev.sh`, `demo.sh`, `verify.sh`, `release-notes.sh`, `check-replica.sh` |
| `.github` | CI workflows, issue and pull request templates |

What each package does in the running system is in [how it works](how-it-works.md#the-go-packages).
`scripts/check-replica.sh` checks a Litestream replica for overlapping or missing files; it is
an operations tool, described in the [GCP deployment guide](../deploy/gcp/README.md#litestream-compaction-fails).

## The checks

[`scripts/verify.sh`](../scripts/verify.sh) is the quality gate. CI runs the same script, one
group per job, so a check that passes locally passes in CI.

```sh
make verify                  # every group
./scripts/verify.sh go web   # only some groups
make test                    # go, tracker and web
make lint                    # lint, then golangci-lint
make format                  # fix Biome and gofmt formatting
```

| Group | Runs |
|---|---|
| `lint` | Biome (format and lint, [`biome.json`](../biome.json)) and gofmt |
| `go` | `go vet`, `go test -race`, golangci-lint ([`.golangci.yml`](../apps/server/.golangci.yml)) |
| `tracker` | Types, tests, a rebuild that fails if `script.js` is stale, the size budget |
| `web` | Types, unit and component tests, the production build, the size budgets |
| `e2e` | Playwright and axe against the Go server with seeded data |
| `infra` | `terraform fmt` and `validate`, shellcheck, hadolint, actionlint, Go and Bun in the Dockerfile match `mise.toml` |

The CI workflow [`ci.yml`](../.github/workflows/ci.yml) runs on every pull request and every
push to `main`:

| Job | Checks |
|---|---|
| Lint | `verify.sh lint` |
| Go tests | `verify.sh go` |
| Docs links | lychee, offline, over every Markdown file: relative links and `#anchors` |
| Tracker | `verify.sh tracker` |
| Dashboard | `verify.sh web` |
| Dashboard end-to-end | `verify.sh e2e`; uploads Playwright traces on failure |
| Infra lint | `verify.sh infra` |
| Docker image | Builds for amd64 and arm64, scans with Trivy, runs the Litestream restore and backup tests |
| Dependency audit | `govulncheck` for Go, `bun audit --prod` for the dashboard |
| CodeQL (go), (javascript-typescript), (actions) | Security scan, from [`codeql.yml`](../.github/workflows/codeql.yml); also weekly |

Three workflows are not required checks.
[`fuzz.yml`](../.github/workflows/fuzz.yml) runs the fuzzers every Sunday ([fuzzing](#fuzzing)).
[`scorecard.yml`](../.github/workflows/scorecard.yml) grades supply-chain practices for the
README badge. [`deploy.yml`](../.github/workflows/deploy.yml) deploys `main` to mlz.no after CI
passes ([GCP deployment](../deploy/gcp/README.md)).

## Tests

| Kind | Where | Run |
|---|---|---|
| Go | `*_test.go` next to the code | `go test -race ./apps/server/...` |
| Tracker | `apps/tracker/src/*.test.ts` (vitest, happy-dom) | `cd apps/tracker && bun run test` |
| Dashboard unit and component | `apps/web/src/**/*.test.ts(x)` (vitest, Testing Library) | `cd apps/web && bun run test` |
| Dashboard end to end | `apps/web/e2e` (Playwright, axe) | `cd apps/web && bun run e2e` |

Go tests open a real SQLite database in a temporary directory rather than fakes, because the
queries are the part most worth testing. Component tests opt into a DOM with
`// @vitest-environment happy-dom` at the top of the file.

Two Go tests keep the reference pages honest: `TestEveryVariableIsDocumented` fails when an
environment variable is missing from [configuration](reference/configuration.md), and
`TestDimensionsAreDocumented` when a breakdown dimension or filter is missing from the
[API reference](reference/api.md).

`TestMigrationsAreAppendOnly` compares each file in
[`store/migrations`](../apps/server/internal/store/migrations) with its SHA-256 in
[`store/testdata/migrations.sha256`](../apps/server/internal/store/testdata/migrations.sha256).
A database records only which versions it has applied, so an edit to a migration that has
shipped would never reach it; the test fails when one is edited, renamed or removed. A new
migration makes it fail with the exact line to append to that file. Never change a line that is
already there.

The e2e setup in [`playwright.config.ts`](../apps/web/playwright.config.ts) builds the server,
seeds 60 days into a throwaway database in the system temp directory, runs the API on :18080
with `DEV_LOGIN=1` and serves the production build on :4173, with the headers in `firebase.json`.
A test fails if the Content-Security-Policy blocks anything. The ports differ from `make dev`,
so both can run at once. Each test runs on desktop, on mobile (Pixel 7) and in the light theme,
and every page gets an axe scan that fails on serious or critical WCAG 2.1 AA problems. Use
`bunx playwright test --ui` in `apps/web` to step through a test in a browser.

### Fuzzing

Code that parses what browsers and proxies send has Go fuzz tests. A plain `go test` only
replays their seed inputs and any saved failures under `testdata/fuzz/`. To search for new
failures, run one fuzzer:

```sh
cd apps/server
go test ./internal/ingest -run '^$' -fuzz '^FuzzEvent$' -fuzztime 1m
```

| Fuzzer | Package | What must hold |
|---|---|---|
| `FuzzEvent` | `ingest` | Stored events belong to the site and every field is clean and within its limit |
| `FuzzUserAgent` | `ingest` | Browser and system are names from fixed lists, never part of the user agent |
| `FuzzClientIP` | `httpx` | The client IP is a parsed address, never raw header text |
| `FuzzCell` | `api` | A CSV cell that a spreadsheet would read as a formula gets a leading `'` |
| `FuzzNormalizeDomain` | `store` | A normalised domain is valid, and normalising it again changes nothing |

`fuzz.yml` runs each fuzzer for five minutes every Sunday. It is not a required check, because a
finding is a new bug to fix, not a reason to block unrelated pull requests. A failed run keeps
the input as an artifact: commit it under `testdata/fuzz/<Fuzzer>/` with the fix, so every later
`go test` replays it. A new fuzzer also needs a row in the workflow's matrix.

## Working on the tracker

The tracker is TypeScript in [`apps/tracker/src`](../apps/tracker/src): `core.ts` holds the
logic, `index.ts` reads the `<script>` tag. esbuild bundles it into
[`apps/server/internal/script/script.js`](../apps/server/internal/script/script.js), which is
committed and embedded in the Go binary.

```sh
make tracker                          # rebuild script.js
cd apps/tracker && bun run size       # rebuild and check the size budget
./scripts/verify.sh tracker           # everything CI checks for the tracker
```

After `make tracker`, restart the server, since the script is embedded at build time, and commit
`script.js` together with the source change. The `tracker` check rebuilds the script and fails
if the committed file differs, so the binary always serves what the source says.

The script must stay under **1100 bytes gzipped**
([`check-size.mjs`](../apps/tracker/check-size.mjs)). It is downloaded on every page of every
tracked site, so every byte costs every visitor. Raise the budget on purpose, never by
accident. What the script does for site owners is in [tracking](tracking.md).

## Working on the dashboard

The dashboard in [`apps/web`](../apps/web) is React 19 with React Router, TanStack Query,
Tailwind v4, shadcn/ui and Recharts, built by Vite. The Vite dev server proxies `/api` to
`http://localhost:8080` (set `API_PROXY` to point it elsewhere), the same way Firebase Hosting
does in production. The dashboard and API share an origin, which the `__session` cookie and the
cross-origin check depend on. `./scripts/verify.sh web` runs the types, tests, build and size
check in one go.

**Generated components.** `src/components/ui` is generated by shadcn (`bunx shadcn add <name>` in
`apps/web`). Do not edit those files; restyle them through the tokens in
[`src/index.css`](../apps/web/src/index.css). Keeping them untouched means a component can be
regenerated without losing work. Biome skips that folder. `sonner.tsx` there is the generated
wrapper and stays in place. `src/hooks/use-mobile.ts` came from shadcn but is edited by hand, so
it is ours to change.

**Size budgets.** After a build, [`check-size.mjs`](../apps/web/check-size.mjs) fails when the
gzipped output grows past its budget:

| What | Budget |
|---|---|
| JavaScript loaded before the first render (the entry and the chunks `index.html` preloads) | 180 KB |
| All CSS | 25 KB |
| Any single lazily loaded chunk | 135 KB |
| All JavaScript | 485 KB |

The budgets leave about 10% headroom, so growth is a decision rather than drift. Keep heavy
libraries in lazy chunks (the charts and the map already are). If a budget has to grow, raise it
in `check-size.mjs` and say why in the pull request.

Once the signed-in shell has mounted, `AppLayout` starts fetching the site layout and the overview
in parallel, instead of the overview waiting for the layout. (Route-level `lazy` would do this
too, but the address then changes only after every chunk has arrived.) The signed-in chunks are
not preloaded from `index.html`: the server turns the landing page on at runtime, so the build
cannot know whether a visitor will need them; `main.tsx` fetches them when there is no landing
page. The theme script in `index.html` preloads the landing page's first picture. That script is allowed by its hash in the
Content-Security-Policy (`firebase.json` and `apps/server/internal/web/web.go`); change the script
and both hashes, or a test fails.

**Screenshots.** The README's screenshots are generated, so they can follow the UI. After a
visible change, run `bun run screenshots` in `apps/web`
([`scripts/screenshots.ts`](../apps/web/scripts/screenshots.ts)). It builds the binary, seeds a
throwaway database with a year of demo traffic, and writes the PNGs to
[`.github/assets`](../.github/assets). It also seeds the public demo
(`seed -public`) and writes the landing page's pictures of it, as WebP in light and dark and in a
wide, a tablet and a phone size, to [`apps/web/public/landing`](../apps/web/public/landing); the
views it takes must match `VIEWS` in
[`product-showcase.tsx`](../apps/web/src/routes/home/product-showcase.tsx). Last it builds the
binary again, so it embeds the new pictures.

**Social cards.** The link preview, [`apps/web/public/og-image.png`](../apps/web/public/og-image.png)
(1200×630), and the repository's social preview, `.github/assets/social-preview.png` (1280×640),
are rendered with the other mlz cards from one template in
[mlz-no](https://github.com/martinzachariassen/mlz-no) (`tools/og/`, `bun run og`) and copied
here. Change them there, and bump the `?v=` on `PREVIEW_IMAGE` in
[`vite.config.ts`](../apps/web/vite.config.ts). Upload `social-preview.png` by hand under the
repository's **Settings, Social preview**; GitHub has no API for it.

### Colours

![The palette in light and dark mode](images/palette.svg)

The UI is greyscale and colour means data: a dashboard is read for its numbers, so the numbers
get the only colour on the screen. Every colour is a token in `src/index.css`, defined for the
light (`:root`) and dark (`[data-theme="dark"]`) themes.

| Role | Token | Used for |
|---|---|---|
| Everything you click or read | greys: `--bg`, `--surface`, `--fg`, `--fg-muted`, ... | Buttons, menus, tabs, surfaces, text |
| Your traffic and the brand | `--accent` (violet) | The main chart line, list bars, heatmap and map, focus ring, wordmark |
| The comparison | `--chart-2` (= `--fg-muted`) | The previous period, dashed |
| Up and down | `--positive`, `--negative` | Deltas with an arrow, the live dot, destructive actions |
| Categories in one chart | `--series-1` to `--series-5` | Top sources over time, the device split |

The series are always used in this order: violet, gold, teal, coral, sky. The order was checked
for colour vision deficiency (sky is last, so it never sits next to violet), so do not reorder
them or cycle past five; a sixth value belongs in "Other". Green and red never stand for a
category. shadcn's own `accent` (`bg-accent`) is a grey hover tint, not violet; use `violet`
when you mean violet. The landing page is the exception: its `.landing` class wears the mlz.no
brand colours. When you change a token, also update the copy of the tokens in the demo page
(`devdata/demo/index.html`) and run `./scripts/verify.sh web e2e` for the axe contrast scan.

## The load test

[`cmd/loadtest`](../apps/server/cmd/loadtest/main.go) sends synthetic page views to a running
server and reports throughput and latency. It writes real events, so give it a throwaway
database.

```sh
DATABASE_PATH=data/load.db PROXY_HOPS=1 INGEST_RATE_LIMIT=0 make run   # leave it running
DATABASE_PATH=data/load.db go run ./apps/server/cmd/analytics sites add -domain example.com
go run ./apps/server/cmd/loadtest -url http://localhost:8080 -site <site-id> \
  -domain example.com -concurrency 32 -duration 15s -vary-ip
```

The server rate-limits per client IP, per visitor and globally. `-vary-ip` sends a different
`X-Forwarded-For` on every request, and `PROXY_HOPS=1` makes the server trust it, so you measure
ingestion rather than the per-IP limit. `INGEST_RATE_LIMIT=0` turns off the global limit; leave
it on to see how the server sheds load with quick `503`s instead of timeouts.

## Cutting a release

Releases are cut only when the maintainer asks. [`CHANGELOG.md`](../CHANGELOG.md) follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/): every user-visible change adds a line
under "Unreleased" in the same pull request. Versions follow
[Semantic Versioning](https://semver.org/); [versioning](versioning.md) says what counts as breaking.

1. Move "Unreleased" under a new `## [X.Y.Z] - YYYY-MM-DD` heading and add its link at the bottom of
   the file. `scripts/release-notes.sh vX.Y.Z` prints the section as the release will show it.
2. Merge that through a pull request.
3. Tag the merge commit on `main` and push the tag:

```sh
git checkout main && git pull
git tag -a v1.1.0 -m "v1.1.0"
git push origin v1.1.0
```

Only repository admins can create `v*` tags. The tag starts
[`release.yml`](../.github/workflows/release.yml), which:

1. runs the whole CI workflow as a gate, and checks that the changelog has a section for the version;
2. builds the image for amd64 and arm64 with a GeoIP file, pushes it to
   `ghcr.io/martinzachariassen/analytics-mlz-no` as `X.Y.Z`, `X.Y`, `X` and `latest`, with an SBOM
   and a signed build provenance;
3. builds static binaries with the dashboard embedded for Linux and macOS (amd64, arm64), with
   `checksums.txt` and a signed provenance bundle;
4. creates the GitHub release with that changelog section as its text.

A tag with a suffix, such as `v1.1.0-rc.1`, becomes a pre-release and does not move `latest`, `X`
or `X.Y`. It takes its text from the `1.1.0` section, which needs no date yet. Production does not wait for a tag: it already runs `main`.

## Repository settings

Settings that cannot live in a workflow file are set in the repository's settings on GitHub, or
with `gh`: squash-only merges with the pull request title as the commit title, a `main` ruleset
(pull request, linear history, signed commits, resolved threads, required checks on an
up-to-date branch), a `release tags` ruleset, the `production` environment that only `main` can
deploy to, Dependabot security updates, private vulnerability reporting, and commit-pinned
actions with a read-only `GITHUB_TOKEN`.

> [!WARNING]
> The required checks are the `name:` of the CI and CodeQL jobs. When you rename a job or add
> one that runs on pull requests, change the `main` ruleset too: a required check
> that never runs blocks every pull request.
