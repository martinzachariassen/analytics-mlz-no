# Plan: a live demo at demo.mlz.no

A public, read-only copy of the dashboard with two made-up sites full of data, linked from the
landing page, so anyone can click through it without signing in. Visits to the landing page and
the demo are counted in the mlz.no dashboard; the signed-in dashboard is never tracked.

Status: PR 1 in progress on `feat/demo-mode`. Tick the boxes as the work lands.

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
- **Cost:** Cloud Run scaled to zero, with the seeded database baked into the image and rebuilt
  nightly so the dates follow today. Expected to stay within the free tier. These are rough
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
      on `http://localhost:8082` with live visits.

Docs

- [x] `docs/reference/configuration.md` (`DEMO`), `docs/reference/cli.md` (`seed -public`),
      `docs/development.md` (`make demo`).
- [x] `docs/how-it-works.md`: the "Public share links" non-goal explains why demo mode is not one.
- [x] `CHANGELOG.md`.

## PR 2 – `feat(web): link to the demo, track the landing page and the demo`

Configuration

- [ ] `/api/auth/config` returns `demo_url` and `tracking: {script, site}`, from `DEMO_URL`,
      `TRACKER_SCRIPT_URL` and `TRACKER_SITE_ID`. Empty means no link and no tracking.

Landing page

- [ ] A "Try the live demo" button in the hero and the header, with `data-mlz-event="demo-open"`.
- [ ] The sign-in button gets `data-mlz-event="sign-in"`; GitHub links count as outbound links
      on their own.

Tracking

- [ ] The tracker is loaded with `data-auto="false"`, and only after `/api/auth/me` has
      answered 401. Page views are sent by hand from `HomePage`.
- [ ] Sign-in leaves through GitHub and comes back with a full page load on `/sites`, where the
      tracker is never loaded. A test checks that no signed-in route sends anything.
- [ ] In the demo, one page view per route with stable paths such as
      `/sites/nordlys-coffee/pages`, and a few click events: `demo-filter`, `demo-period`,
      `demo-report`.
- [ ] CSP: `https://t.mlz.no` in `script-src` and `connect-src`, in `apps/web/firebase.json`
      and in `apps/server/internal/web/web.go` (built from configuration there).

Local

- [ ] `make dev` seeds two more sites, "Landing page (local)" and "Live demo (local)". No name
      may contain another demo site's name, because the e2e tests find sites by name.
- [ ] The landing page on :5173 and `make demo` on :8082 send to them with
      `data-allow-localhost="true"`.

Docs

- [ ] `docs/reference/configuration.md` (the three variables), `docs/privacy.md` if the
      landing page's own counting needs a line, `CHANGELOG.md`.

## PR 3 – `feat(deploy): host the demo at demo.mlz.no`

- [ ] A Cloud Run service scaled to zero, with its own service account and no access to the
      production bucket. No Litestream.
- [ ] The image carries the seeded database; a nightly rebuild keeps the dates current.
- [ ] Live visits on Cloud Run: `make demo` runs `seed -public -live` as a second process, which
      a single container does not. Without it Realtime is empty once the seeded visits are older
      than five minutes.
- [ ] DNS for `demo.mlz.no`.
- [ ] Martin runs Terraform `plan` and `apply`.

## After the deploy (Martin)

- [ ] Create two sites in the production dashboard: `analytics.mlz.no` and `demo.mlz.no`.
      `mlz.no` also matches every subdomain, so these need their own site ids to stay out of
      mlz.no's numbers.
- [ ] Set `DEMO_URL`, `TRACKER_SCRIPT_URL` and `TRACKER_SITE_ID` on both services.
- [ ] Check that a visit to the landing page and to the demo shows up, and that a signed-in
      session sends nothing.
