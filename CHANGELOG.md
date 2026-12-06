# Changelog

All notable changes are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). Until 1.0, minor versions may contain breaking changes.

## [Unreleased]

The first public release. Everything below is new; the project was never published before it.
Version `0.1.0` was prepared on 4 November 2026 but never tagged, so this release replaces it.

### Counting

- A tracking script of about 1 KB gzipped (CI fails above 1100 bytes) that sets no cookies and
  stores nothing in the browser. It counts page views, single-page-app navigation (hash routers
  with `data-hash="true"`), outbound links and custom events from HTML (`data-mlz-event`) or
  JavaScript (`window.mlz.track`). See [tracking](docs/tracking.md).
- Visitors are counted with a hash of a daily salt, the site, the IP address and the user agent.
  The salt is replaced and the old one deleted just after midnight UTC, so no visitor can be
  followed from one day to the next. See [privacy](docs/privacy.md).
- No IP address, user agent, query string, referrer path or fragment is stored. Countries come
  from a local DB-IP file; browser, OS and device are stored without versions.
- Bots, crawlers and automated browsers are answered `202` and not stored. Rate limits per
  client and per upstream address (`429`), server-wide limits, a bounded write queue and a
  database size cap (`MAX_DATABASE_MB`, 5 GiB unless you change it, `503`) keep the server up under a flood.

### Dashboard

- Visitors, visits, page views, views per visit, bounce rate and visit duration, compared with
  the previous period or the year before, by hour, day, week or month.
- Reports by page, entry and exit page, referrer, UTM source, medium and campaign, country,
  browser, OS and device, and events with their properties. Any row opens a detail sheet and can
  filter the whole dashboard.
- Realtime, goals with conversion rates (events or page patterns such as `/blog/*`, counted over
  past traffic too), an active-hours heatmap and a visitor map.
- CSV export of report tables and the main chart, a ⌘K menu, keyboard shortcuts, light and dark
  themes, and a layout that works on phones. Accessible to WCAG 2.1 AA, checked with axe in the
  end-to-end tests.
- A new site waits for its first event with the tracking snippet and troubleshooting tips, and
  switches to the dashboard by itself when it arrives.
- Sign-in with GitHub (OAuth with PKCE). Only accounts listed in `ALLOWED_GITHUB_USERS` as
  `username:id` can sign in; removing one signs it out at its next request.

### Running it

- One binary, `analytics`, with the dashboard and the tracking script built in, and one SQLite
  file. Commands to add sites, purge spam, revoke sessions, check a database file and seed demo
  data. See the [CLI reference](docs/reference/cli.md).
- With a bucket configured, [Litestream](https://litestream.io) copies the database to object
  storage every second, and an event is answered only once it is in the replica, so an accepted event survives a crash.
  `REQUIRE_REPLICA=1` refuses to start on an empty replica instead of starting over.
- A Docker image (amd64 and arm64) that runs as an unprivileged user on a read-only file system,
  and a Compose file bound to `127.0.0.1`. See [self-hosting](docs/self-hosting.md).
- A reference deployment on Google Cloud (Cloud Run, Firebase Hosting, Cloud Storage) in
  Terraform, with hourly and daily backups, an optional off-site copy that cannot be deleted
  before its retention ends, alerts, an operations dashboard and a runbook. With `demo_domain` it
  also hosts the public demo on its own service, from an image seeded at every deploy. See
  [deploy/gcp](deploy/gcp/README.md).
- `make dev` runs the server, the dashboard and a demo site with two years of synthetic traffic
  and one-click sign-in.
- `DEMO=1` serves a public, read-only dashboard without sign-in, and `analytics seed -public`
  fills it with two made-up sites, a blog and a coffee shop, from a year back to a year ahead. The
  server opens that file immutable and never counts an event before its time, so the demo stays
  current for a year without writing anything. `make demo` runs it on
  <http://demo.localhost:8082>. See [configuration](docs/reference/configuration.md#landing-page-and-public-demo).
- `/` is a plain sign-in page. `LANDING_PAGE=1` shows the project's landing page there instead.
- `DEMO_URL` makes the live demo the landing page's main action: a "Try the live demo" button in
  the hero and the closing call, a "Live demo" link in the header, an "Open in the live demo" link
  on the dashboard pictures, and "See it in the demo" links on the dashboard's feature cards. With
  a demo, "Sign in with GitHub" leaves the hero and the header for a link in the footer. The demo's
  banner links to the
  project and to self-hosting. With `TRACKER_SCRIPT_URL` and `TRACKER_SITE_ID`, the landing page
  (for visitors who are not signed in) and the public demo count their own page views, with their
  `utm_*` tags, and a few clicks, such as which entry point opened the demo and which FAQ
  questions were read; the signed-in dashboard is never tracked.
- The landing page shows the real dashboard: screenshots of last month in the public demo's shop
  (Overview, Sources, Events) in the page's theme, each opening on what that view adds, with
  pictures of their own on phones and tablets, generated by `bun run screenshots`. Sections enter
  as they
  scroll into view, the struck-out request and the deleted salts are drawn as they appear, the FAQ
  opens smoothly, the header stays at the top with a menu on phones, and every link and button
  answers the pointer the same way. With reduced motion nothing moves. The page is about a fifth
  shorter: the stored-fields table is left to the privacy page.
- A link to the landing page shows a description and a picture when it is shared. Build with
  `SITE_URL` (`make web SITE_URL=…`, the `SITE_URL` Docker build argument or repository variable)
  so the picture's address is absolute. See
  [configuration](docs/reference/configuration.md#build-arguments).
- Search engines may index the landing page at `/` on `PUBLIC_URL`'s host, when it is on. Every other page,
  every other host and the demo still answer with `X-Robots-Tag: noindex`, and `SITE_URL` adds a
  canonical link. See [the dashboard](docs/reference/api.md#the-dashboard).
- The browser's toolbar takes the landing page's colours on the landing page.
- `GET /api/auth/config` says whether the browser is signed in (`signed_in`), so the landing page
  no longer calls `/api/auth/me` and a visitor's console shows no `401`.
- The public demo's shop sends a newsletter every Thursday and holds a sale from the 20th to the
  24th of each month, and visitors from its traffic spike rarely buy, so Overview, Sources and
  Events each tell their own story.

### Security and supply chain

- Every dashboard route is protected against cross-site requests (`http.CrossOriginProtection`),
  sessions end after 7 days unused and 30 days at most, and every response carries strict
  security headers.
- Base images and the Litestream binary are pinned by digest and GitHub Actions by commit. CI
  scans the image with Trivy and the code with CodeQL and `govulncheck`, and runs fuzz tests;
  the release image carries an SBOM, and the image and binaries carry signed build provenance
  (`gh attestation verify`).
- Deleted rows are overwritten with zeros (`secure_delete`), so yesterday's salt does not linger
  in free space in the database file. Backups hold no salt at all: `backup.sh` removes it from
  every copy with the new `analytics db strip-salts`. The write-ahead log and the Litestream
  replica can hold an old salt for up to about two days; [privacy](docs/privacy.md#where-an-old-salt-can-still-be)
  lists every copy.
- Report vulnerabilities privately, as described in the [security policy](.github/SECURITY.md).

[Unreleased]: https://github.com/martinzachariassen/analytics-mlz-no/commits/main
