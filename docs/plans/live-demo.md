# Plan: a live demo at demo.analytics.mlz.no

A public, read-only copy of the dashboard with two made-up sites full of data, linked from the
landing page, so anyone can click through it without signing in. Visits to the landing page and
the demo are counted in the mlz.no dashboard; the signed-in dashboard is never tracked.

Status: PR 1 in review (#99), PR 2 in review (#100), PR 2b in review (#101), PR 3 in progress on
`feat/demo-deploy`. Tick the boxes as the work lands.

## Decisions

- **The real binary, not a static mock.** Filters, date ranges, breakdowns and Realtime only
  work against the real API; pre-computed JSON cannot cover the combinations.
- **A separate instance with only synthetic data.** Its own Cloud Run service, its own SQLite
  file filled by `analytics seed`, its own service account with no access to the production
  bucket. There is no real data to leak, even if demo mode has a bug.
- **No sign-in and no cookie in the demo.** Every request is served as a fixed read-only user.
  No sessions are created.
- **Two sites:** Fjord Labs Blog (the existing blog profile) and Nordlys Coffee (a new shop
  profile, to show goals and conversion rates).
- **Tracking is opt-in by configuration.** With the tracking variables empty nothing is loaded,
  so self-hosters get no tracking they did not ask for.
- **A frozen file, read for a year.** `seed -public` writes a year of traffic back and a year
  ahead, and no query counts an event after the current time, so every period and Realtime stay
  current without anything running or writing. The server opens the file immutable. The image is
  seeded once per release, which also keeps the file's schema in step with the binary; the server
  refuses a file whose migrations do not match its own.
- **Cost:** Cloud Run scaled to zero, with the seeded database baked into the image. No nightly
  rebuild, no scheduler, no second process. Expected to stay within the free tier. These are rough
  estimates; current pricing has not been checked.

## PR 1 – `feat: read-only demo mode`

Server

- [x] `DEMO=1` in `config`. Refused together with GitHub sign-in or `DEV_LOGIN`, like the
      `DEV_LOGIN` guard.
- [x] In demo mode `auth.Require` serves every request as a fixed read-only user `demo`;
      `/api/auth/me` answers `{"login":"demo","demo":true}`. No session, no cookie.
- [x] Every `/api` request other than `GET` and `HEAD` answers `403 demo is read-only`, checked
      in one wrapper around the whole router in `server.New` so new endpoints are covered too.
- [x] `/api/event` is off in demo mode; only the live-visit generator writes.
- [x] A read rate limit on the API in demo mode, keyed on `httpx.ClientIP`, peer limiter first.

Data

- [x] `seed -public`: Fjord Labs Blog (`fjordwriting`, `fjordlabs.example`) and Nordlys Coffee
      (`coffeeroasts`, `nordlyscoffee.example`), with fixed site ids so demo URLs stay stable.
- [x] `devdata.Shop` profile: products, cart, checkout; goals `checkout-complete` (event) and
      `/products/*` (path), plus `subscribe`.

Dashboard

- [x] A "Demo" banner when `me.demo` is set.
- [x] Controls that change something are hidden in the demo: add site, goals, rename, delete,
      sign out. Purge has no control in the dashboard.

Local

- [x] `make demo`: embed the dashboard, seed a fresh `data/demo.db`, run `serve` with `DEMO=1`
      on `http://demo.localhost:8082` with live visits.

Docs

- [x] `docs/reference/configuration.md` (`DEMO`), `docs/reference/cli.md` (`seed -public`),
      `docs/development.md` (`make demo`).
- [x] `docs/how-it-works.md`: the "Public share links" non-goal explains why demo mode is not one.
- [x] `CHANGELOG.md`.

## PR 2 – `feat(web): link to the demo, track the landing page and the demo`

Configuration

- [x] `/api/auth/config` returns `demo_url` and `tracking: {script, site}`, from `DEMO_URL`,
      `TRACKER_SCRIPT_URL` and `TRACKER_SITE_ID`. Empty means no link and no tracking. The URLs
      must be `http(s)` with a plain host, because they end up in links and in the CSP.

Landing page

- [x] A "Try the live demo" button in the hero and a "Live demo" link in the header, with
      `data-mlz-event="demo-open"` and `data-mlz-event-position`.
- [x] The sign-in buttons get `data-mlz-event="sign-in"`; GitHub links count as outbound links
      on their own.

Tracking

- [x] The tracker is loaded with `data-auto="false"`, and only after `/api/auth/me` has
      answered 401. Page views are sent by hand from `HomePage`.
- [x] Sign-in leaves through GitHub and comes back with a full page load on `/sites`, where the
      tracker is never loaded. Tests check that a signed-in user never loads the script, on the
      home page or in the dashboard.
- [x] In the demo, one page view per route. The paths are stable because the site ids are fixed
      (`/sites/coffeeroasts/pages`). Click events: `demo-period` and `demo-filter`. A report is a
      route, so a page view already counts it; no `demo-report`.
- [x] CSP: the binary adds the tracker's origin to `script-src` and `connect-src`
      (`apps/server/internal/web/web.go`). `firebase.json` is unchanged: analytics.mlz.no loads
      the script from its own origin, `https://analytics.mlz.no/api/script.js`.

Local

- [x] `make dev` seeds two more sites with fixed ids: "Landing page (local)" (`devfrontpage`,
      `landing.localhost`) and "Live demo (local)" (`devdemosite2`, `demo.localhost`).
- [x] The landing page on <http://landing.localhost:5173> and `make demo` on
      <http://demo.localhost:8082> send to them with `data-allow-localhost="true"`. Separate
      `.localhost` hosts, because an event only counts for the site whose domain matches its host.

Docs

- [x] `docs/reference/configuration.md` (the three variables), `docs/privacy.md`,
      `docs/development.md`, `docs/reference/cli.md`, `CHANGELOG.md`.

## PR 2b – `feat: serve the demo from a frozen file`

- [x] `seed -public` seeds a year back and a year ahead (`devdata.Options.Ahead`); growth levels
      off after today and the big spike comes back every four weeks, so "Last 30 days" always
      has one. `-live` is refused with `-public`.
- [x] Every event query, Realtime and a site's last event stop at the current time.
- [x] `store.Freeze` leaves WAL mode and vacuums; `store.OpenImmutable` opens the file with
      `mode=ro&immutable=1` and refuses one whose migrations differ from the binary's.
- [x] With `DEMO=1`, `serve` opens the file immutable and runs no maintenance loop.
- [x] `make demo` seeds once and runs only the server.
- [x] Docs: configuration, CLI, development, how it works, `CHANGELOG.md`.

## PR 3 – `feat(deploy): host the demo at demo.analytics.mlz.no`

- [x] `--target demo` in the Dockerfile seeds the database during the build with the same
      commit's code (`TZ=Europe/Oslo`, so the daily pattern peaks in Norwegian daytime) and bakes
      it into the server image with `DEMO=1`. `SEEDED_AT` changes on every build, so a cached file
      never carries old dates into a new release. About 25 MB more, compressed.
- [x] `deploy/docker/test-demo.sh`: the image starts on a read-only file system, serves both
      sites, refuses writes, has traffic today and nothing after now. CI builds and runs it on
      every pull request.
- [x] `make deploy-demo` and the last step of the Deploy workflow (with `GCP_DEMO_SERVICE`), so
      every merge to `main` reseeds the demo. A failure there leaves production alone.
- [x] Terraform (`demo.tf`, off while `demo_domain` is empty): a Cloud Run service scaled to
      zero, with its own service account without any role and no access to the production
      bucket; an image repository that keeps one image; a domain mapping; deploy permissions.
- [x] `landing_tracker_site_id` and `demo_tracker_site_id` set `TRACKER_*` on both services, and
      `DEMO_URL` follows `demo_domain`.
- [ ] Martin verifies `mlz.no` in Search Console, runs Terraform `plan` and `apply`, sets
      `GCP_DEMO_SERVICE` and creates the DNS records (deploy/gcp/README.md, step 12).

## After the deploy (Martin)

- [ ] Create two sites in the production dashboard: `analytics.mlz.no` and `demo.analytics.mlz.no`.
      `mlz.no` also matches every subdomain, so these need their own site ids to stay out of
      mlz.no's numbers.
- [ ] Set `landing_tracker_site_id` and `demo_tracker_site_id` to their ids and apply. Both
      load `https://analytics.mlz.no/api/script.js`: the landing page from its own origin, which
      `firebase.json` already allows, and the demo through the CSP the binary writes.
- [ ] Check that a visit to the landing page and to the demo shows up, and that a signed-in
      session sends nothing.
