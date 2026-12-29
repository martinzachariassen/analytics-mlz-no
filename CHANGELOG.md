# Changelog

All notable changes are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). [Versioning](docs/versioning.md) says what that covers.

## [Unreleased]

## [1.2.1] - 2026-12-29

A patch release. It fixes a mistake in 1.2.0's change to the daily salt: after the server's clock
had run more than a day ahead, one salt could stay in use for many days. Upgrade if you run 1.2.0.

### Fixed

- If the server's clock jumped ahead and was then corrected, the salt made for the future day was
  used every day until that date, so visitors could be linked across days. A salt from more than
  one day ahead is now replaced.

## [1.2.0] - 2026-12-29

Fixes from a review of the whole project. The Google Cloud setup stops keeping visitors' IP
addresses in Cloud Run's request log, the daily salt can no longer move back a day around
midnight, and the dashboard's sign-in limit no longer trips for people sharing an address. Two
admin commands refuse runs that could damage a live database; they are listed under Changed,
because a script that relied on the old defaults now stops with an error.

### Changed

- `analytics db strip-salts` requires `-path` and no longer defaults to `DATABASE_PATH`. A bare
  run deleted today's salt from the live database and rewrote it, which the docs say never to do.
  `backup.sh` already passes `-path`.
- `analytics seed` refuses to run without `DEV_LOGIN=1`, as `seed -reset` already did, and
  `analytics seed -public` refuses a `DATABASE_PATH` that already holds data. Before, either run by
  mistake in production added up to two years of made-up traffic to the real database, and
  `-public` then rewrote the file. `make dev`, `make demo`, the end-to-end tests and the demo
  image are unaffected.

### Fixed

- `GET /api/auth/config` and `GET /api/auth/me` no longer count against the sign-in rate limit.
  The dashboard reads them on every page load, so several people behind one address could get
  `429 Too Many Requests` just by using it.
- The Google Cloud setup drops Cloud Run's own request log for the server and the demo. Cloud
  Logging kept it for 30 days, with each visitor's IP address and user agent. Run
  `terraform apply` in `deploy/gcp/terraform/main` to add the exclusion
  ([deploy/gcp](deploy/gcp/README.md#logs)).
- A page view that arrived just before midnight UTC could bring back yesterday's salt and delete
  the new day's, so visitors right after midnight were counted twice and a salt for a day that had
  ended stayed stored. The salt now only moves forward.
- A request for a malformed site id, such as `/api/sites/<18 KB of junk>/stats`, is answered
  `404` without entering the site cache. Before, the cache kept every such id for a minute, so on
  an open demo (`DEMO=1`) anyone could grow the server's memory by hundreds of megabytes.
- A site domain whose punycode form is itself invalid, such as `ℵʆ.com`, is rejected. Before, it
  was stored as `xn--2oa79n.com`, a domain the server refuses when given directly.
- A dashboard change, sign-in, sign-out or session renewal whose client hung up before the answer
  now still waits for the replica. Before, the wait stopped with the request, and on Cloud Run the
  instance could lose its CPU before the change reached Litestream's replica.
- `analytics sites`, `events` and `sessions` no longer create an empty database when
  `DATABASE_PATH` points at a file that does not exist, such as when run from the wrong folder.
  They stop with an error naming the full path. Before, `sessions revoke` printed
  `Revoked 0 sessions.` and left a leaked session valid.
- With `REPLICA_LEASE=1`, an instance whose write to take the lease reached Cloud Storage but whose
  answer was lost takes the lease on its next try, instead of waiting about 35 seconds for its own
  lease to expire before it can start.
- Picking another site from the command menu (⌘K) keeps the period and comparison but drops the
  filters, tab, picked event and open detail, as the site picker in the sidebar already did. They
  belong to the first site's data, so the other site showed zeros.
- On the Realtime page, the panel that opens for a page, source or country no longer applies
  filters carried over in the address from another view. Realtime shows no filters, so the panel
  showed filtered numbers with nothing on screen saying so. Its "Filter dashboard by this" now
  opens the overview filtered by that value alone, and its "Open" link leaves the hidden filters
  behind too.
- The shares on the Realtime page are measured against every visitor of the last 30 minutes, as
  on the overview. They were measured against the sum of the listed rows, which leaves out
  everything past the top 10 and counts a visitor once per page, so 20 countries with one
  visitor each showed 10% each instead of 5%. `GET /api/sites/{id}/realtime?detail=1` has a new
  field, `recent_visitors`, with that total.
- On the sites list, the sparklines for "Today" stop at the current hour instead of dropping to
  zero for the hours still to come, as the overview's sparklines already did.

## [1.1.1] - 2026-12-29

A patch release. On Cloud Run, the maintenance run just after midnight UTC no longer raises a
false "server logged an error" alert every night, and a replica sync that times out now logs
which step was slow.

### Fixed

- A maintenance run whose replica sync fails is logged as a warning
  (`maintenance changes not yet replicated`), not as `replica sync failed`. On Cloud Run the run
  just after midnight UTC often has no CPU to upload with, which raised a false alert every night.
  The change is replicated by the next sync.
- A replica sync that runs out of time logs Litestream's error, which names the slow step,
  instead of a bare `context deadline exceeded`.

## [1.1.0] - 2026-12-17

A minor release. It adds a replica lease, so instances on Cloud Run take turns on the database
instead of writing at once during a deploy, and makes every write wait for the replica. The
tracking script now honours Global Privacy Control, so counts can drop a little. It also carries
the Go security fixes of December 2026: anyone running 1.0.x should upgrade.

### Added

- `REPLICA_LEASE=1` (Docker image, `gs://` replicas on Google Cloud) makes instances take turns
  on the database through a lease next to the replica. A new instance waits before it restores,
  and the old one stops, replicates its last writes and hands over. Before, during every deploy on
  Cloud Run two instances wrote at once: events taken by the old one in those seconds were lost,
  and the replica got overlapping files that stopped Litestream's compaction. The Google Cloud
  setup turns it on. Requests in the few seconds of a handover get `503` with `Retry-After`.
- `analytics lease acquire`, which the image's start script uses to take the lease.

### Changed

- `serve` gives running requests 4 seconds to finish on shutdown (was 5), to leave time for
  releasing the lease.
- Terraform: deploying from GitHub Actions needs the new `github_repository_id` variable (the
  repository's numeric id). Google Cloud now accepts deploy tokens only from `deploy.yml` in that
  repository, so a repository that takes over the name, or another workflow, cannot deploy.
- The Deploy workflow builds the dashboard in a job without credentials, and publishes it with
  `make publish-web` and the firebase-tools version in `bun.lock`.
- The tracking script sends nothing from a browser with Global Privacy Control turned on. A site
  cannot turn this off. Visitors whose browser or extension sends the signal (Brave and DuckDuckGo
  do by default) are no longer counted, so counts can drop a little.
- The link preview and the repository's social preview are the mlz social cards, rendered in
  mlz-no with the rest. `bun run screenshots` no longer makes them.
- The dashboard starts fetching a site's pages as soon as the app has loaded, instead of one after
  another: with 150 ms per request, the overview chunks arrive after 577 ms instead of 722 ms. The calendar, the detail
  sheet and the map load when needed, the map starts loading as soon as its card appears, and the
  landing page's first picture is requested before the bundle has loaded.
- The dashboard's first load is about 23% smaller (162 KB instead of 211 KB gzipped): the signed-in
  app is fetched next to the sign-in form, and not at all on the landing page.

### Fixed

- With a replica, dashboard changes, sign-in and sign-out, session renewal and the hourly
  maintenance now wait for Litestream to replicate them, as events already did (at most 2 seconds
  for a request). Before, such a write could stay only on an instance that then lost the replica
  lease, and that instance's Litestream could later overwrite the new holder's replica files
  (#150).
- With `REPLICA_LEASE=1`, a shutdown that had to cut off running requests no longer releases the
  lease: their writes could land after the last sync and be missing from the replica the next
  instance restores. The lease expires by itself instead. A lease another instance had already
  taken is no longer logged as released.
- Built with Go 1.27.5 and `golang.org/x/net` 0.64.0, and the Docker image ships Litestream 0.5.21
  (built with Go 1.26.12), for the Go security fixes of December 2026 (CVE-2026-97044,
  CVE-2026-97047 to -97050, CVE-2026-97053).
- The dashboard sends `Cross-Origin-Opener-Policy: same-origin`, serves `.webp` files as
  `image/webp`, and no longer caches the wordmark font for a year under a name without a hash:
  it moved into `/assets/`, where the name changes with the file.
- The tracking code in settings is shown only once the server has answered, with the site's own
  id, never with text taken from the address bar.
- A link from another subdomain of the dashboard's site (`Sec-Fetch-Site: same-site`) to the sign-in
  address no longer signs you out. Only links from other sites were caught before.
- Stored strings lose invisible characters too: zero-width spaces, word joiners, byte order marks,
  text-direction marks and Unicode line separators. Two paths or campaign names that look the same
  now count as one. Values stored before are not changed.
- Dashboard: a date range longer than the API accepts (1830 days), or a year before 2000, in the
  address no longer breaks the page, and the calendar greys out days that are too far back.
- Dashboard: a second "is not" or "contains" filter on the same dimension is added instead of
  replacing the first, so several values can be excluded. An "is" filter still replaces.
- Dashboard: the same filter twice in the address counts once, and an action that changes nothing
  no longer adds a history entry.
- Dashboard: switching site keeps the period and comparison, and drops filters and view settings
  that belonged to the old site.
- Dashboard: a change of 0.4% no longer shows an arrow, the search and "show more" in a report
  start over when the tab or site changes, and keyboard shortcuts stay off while a confirmation
  dialog is open.
- Dashboard: closing the add-site dialog before the site is created no longer jumps to it, deleting
  a site forgets its cached numbers, a new value with no baseline ranks as the biggest rise when
  sorting by change, and "Busiest was" names the day or year.
- Dashboard, assistive technology: fields have a border that shows against the page (3:1), the
  chosen row of a list or menu has a tint and a bar, the filter's is, is not and contains buttons
  and the period presets say which is pressed, filter chips say what they remove, the calendar's
  days are named by their number, and the current page is marked in the sidebar.
- Dashboard, keyboard: the world map is one tab stop with the arrow keys moving between countries,
  focus moves on to the next goal after one is removed, and a failing card shows its error as text
  instead of interrupting a screen reader. Settings show the error when the site fails to load.

## [1.0.1] - 2026-12-09

A patch release with a security fix for the sign-in allowlist. Anyone who lists GitHub accounts
without an id in `ALLOWED_GITHUB_USERS` should upgrade.

### Changed

- The container image is built on Alpine 3.25 (was 3.24).

### Fixed

- The landing page always has **Sign in** in its header. With `DEMO_URL` set, it used to be only a
  small link in the footer. `/login` is now a sign-in page you can bookmark, instead of a redirect
  to `/`.
- A site that removes `utm_*` tags from the address bar after a visitor arrives (a common
  `history.replaceState`) no longer gets a second page view. Before, every campaign visit counted
  twice and never as a bounce. The tracker now compares pages without their query string.
- Charts and KPI sparklines no longer go blank while a new period or filter loads; the previous
  numbers stay drawn until the new ones arrive.
- The dashboard no longer lets you add an eleventh filter, which the API ignored without a word.
  The filter button is hidden at the limit of 10, and other ways of filtering say so.
- `scripts/check-replica.sh` no longer reports "ok" when it checked nothing. It now fails when
  gcloud cannot list the replica (no credentials, a wrong bucket), when a local copy has no `ltx`
  directory, and when no level has any files.
- `make dev` shows the demo site's real address again in its overview.

### Security

- An account renamed at GitHub needs a `username:id` entry in `ALLOWED_GITHUB_USERS` for its first
  sign-in under the new name. Before, a former user could rename onto a name the list named without
  an id, which had never signed in, and get access again.

## [1.0.0] - 2026-12-07

The first public release: cookie-free web analytics you can host yourself, as one Go binary and one
SQLite file.

### Counting

- A tracking script of about 1.1 KB gzipped that sets no cookies and stores nothing in the browser.
  It counts page views, single-page-app navigation, outbound links and custom events. See
  [tracking](docs/tracking.md).
- Unique visitors, counted with a hash whose salt is replaced every day, so nobody is followed from
  one day to the next.
- No IP address, user agent, query string or referrer path is stored. [Privacy](docs/privacy.md)
  lists every field.
- Bots are filtered out, and rate limits and a database size cap keep the server up under a flood.

### Dashboard

- Visitors, visits, page views, bounce rate and visit duration, compared with the previous period or
  the year before.
- Reports by page, source, campaign, country, browser, OS, device and event. Any row can filter the
  whole dashboard.
- Realtime, goals with conversion rates, an active-hours heatmap and a visitor map.
- CSV export, keyboard shortcuts, light and dark themes, and a layout that works on phones.
- Sign-in with GitHub, for the accounts you list.

### Running it

- A Docker image for amd64 and arm64, a Compose file, and binaries for Linux and macOS. See
  [self-hosting](docs/self-hosting.md).
- Continuous backup to object storage with [Litestream](https://litestream.io).
- Commands to add sites, purge spam, sign users out and check a database. See the
  [CLI reference](docs/reference/cli.md).
- A public, read-only demo mode (`DEMO=1`) and an optional landing page (`LANDING_PAGE=1`).
- A reference deployment on Google Cloud in Terraform. See [deploy/gcp](deploy/gcp/README.md).

### Security

- The container runs as an unprivileged user on a read-only file system.
- The image carries an SBOM, and the image and the binaries carry signed build provenance.
- Report vulnerabilities privately, as described in the [security policy](.github/SECURITY.md).

[Unreleased]: https://github.com/martinzachariassen/analytics-mlz-no/compare/v1.2.1...HEAD
[1.2.1]: https://github.com/martinzachariassen/analytics-mlz-no/compare/v1.2.0...v1.2.1
[1.2.0]: https://github.com/martinzachariassen/analytics-mlz-no/compare/v1.1.1...v1.2.0
[1.1.1]: https://github.com/martinzachariassen/analytics-mlz-no/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/martinzachariassen/analytics-mlz-no/compare/v1.0.1...v1.1.0
[1.0.1]: https://github.com/martinzachariassen/analytics-mlz-no/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/martinzachariassen/analytics-mlz-no/releases/tag/v1.0.0
