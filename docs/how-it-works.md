# How it works

This page explains the whole system: what the parts are, what happens when someone opens a page
on a tracked site, how visitors are counted without cookies, what each number on the dashboard
means, how data is kept safe, and why it is built this way. Read it if you want to understand
the project before you host it, change it or trust it. The first part of each section is plain
language; the details follow.

On this page:

- [The parts](#the-parts)
- [The life of a page view](#the-life-of-a-page-view)
- [Visitors and visits](#visitors-and-visits)
- [What the numbers mean](#what-the-numbers-mean)
- [The data model](#the-data-model)
- [At midnight and in the background](#at-midnight-and-in-the-background)
- [Durability](#durability)
- [Bots and abuse](#bots-and-abuse)
- [Dashboard sign-in](#dashboard-sign-in)
- [The Go packages](#the-go-packages)
- [Design choices](#design-choices)
- [Out of scope (and why)](#out-of-scope-and-why)

## The parts

There are four parts. A small script on your website tells the server that a page was opened.
The server checks the message, turns it into an anonymous record and writes it to one database
file. Litestream, a separate program in the same container, copies that file to object storage
as it changes. The dashboard, a web page served by the same server, shows the numbers to people
who have signed in with GitHub.

```mermaid
flowchart LR
  V["Visitor's browser with script.js"] -->|"page views and events"| S["analytics server (one Go binary)"]
  O["Site owner's browser"] -->|"dashboard and API"| S
  S --> DB["SQLite file"]
  S -.->|"sign-in"| GH["GitHub"]
  G["Country database file"] --> S
  L["Litestream"] -->|"reads changes"| DB
  L --> R["Replica in object storage"]
```

| Part | Where | What it does |
|---|---|---|
| Tracking script | [`apps/tracker`](../apps/tracker/src/core.ts) | About 1.1 KB gzipped. Sends a page view on load and on single-page-app navigation, outbound link clicks and custom events. Never reads or writes cookies. |
| Server | [`apps/server`](../apps/server/cmd/analytics/serve.go) | One binary: the event endpoint, the dashboard API, sign-in, the embedded dashboard and admin commands. |
| Database | one SQLite file (`DATABASE_PATH`) | Everything: sites, events, the daily salt, users, sign-in sessions, goals. |
| Litestream | [`deploy/docker`](../deploy/docker/entrypoint.sh) | Restores the file from the replica at start, then copies every change to object storage. |
| Dashboard | [`apps/web`](../apps/web/src/lib/metrics.ts) | React app built into the binary and served on the same origin as the API. |

How to run it is in [self-hosting](self-hosting.md); the Google Cloud setup behind mlz.no, with
Firebase Hosting in front of Cloud Run, is in [deploy/gcp](../deploy/gcp/README.md).

## The life of a page view

When a visitor opens a page, the script sends a small JSON message to `POST /api/event`. The
server answers only after the event is stored and, with a replica, copied there (it waits at most
two seconds for that), but the browser does not wait for the answer, so the visitor never notices.

```mermaid
sequenceDiagram
  participant B as Browser
  participant S as Server
  participant D as SQLite file
  participant L as Litestream
  participant R as Replica
  B->>S: GET /api/script.js
  B->>S: POST /api/event with site, url, referrer
  S->>S: limits, bot check, validate, hash visitor
  S->>D: insert event, assign visit
  S->>L: sync now and wait
  L->>R: upload the change
  L-->>S: synced
  S-->>B: 202 Accepted
```

Step by step, in [`ingest.Handler`](../apps/server/internal/ingest/ingest.go):

1. **In the browser.** The script skips localhost, automated browsers (`navigator.webdriver`),
   visitors who set `mlz_ignore` in `localStorage`, and Do Not Track when the site asks for it.
   It removes every query parameter except `utm_*`, sends only the scheme and host of the
   referrer, and posts with `fetch` as `text/plain`, which needs no CORS preflight.
2. **Rate limits and pause.** See [bots and abuse](#bots-and-abuse).
3. **Bot check.** A bot gets `202` and nothing is stored, so it learns nothing.
4. **Read the body.** At most 8 KB of JSON, any content type.
5. **Check it belongs to the site.** The site id must have the right shape and exist. The page
   URL must be `http` or `https` on the site's domain or a subdomain (`www.` is ignored), and the
   `Origin` header must match too. `Origin: null` is refused because any page can produce it from a
   sandboxed iframe. All of these fail with the same vague `400 invalid event`.
6. **Build the record.** Clean every string of control, bidi and invisible characters and cut it to length.
   Keep the path (plus a `#/route` for hash routers), the referrer's host unless it is the site
   itself, the UTM tags, up to 20 props, and browser, OS and device parsed from the user agent.
   An `outbound-link` event keeps only the origin and path of the link. Look up the country in
   the local database, then compute the visitor id. The IP address and user agent are dropped
   here; see [privacy](privacy.md#what-is-stored-for-each-event) for the full list of stored fields.
7. **Per-visitor limit.** Over it, the event is answered `202` and dropped.
8. **Store.** Wait up to 2 seconds for one of 32 write slots, then insert the event and assign
   its visit in one transaction.
9. **Replicate.** Ask Litestream to sync and wait up to 2 seconds. Then answer `202`.

The endpoint and its status codes are listed in the [API reference](reference/api.md#the-event-endpoint). How to add
the script to a site is in [tracking](tracking.md#add-the-script).

## Visitors and visits

### The daily salt, in plain words

The server needs to tell "the same person opened another page" from "a new person arrived",
without giving anyone a cookie or an id they carry around. It does this with a daily secret.

Each day the server makes up a new random secret, called the salt. When a page view arrives, it
mixes the salt with the site, the visitor's IP address and their browser description, and keeps
only the result: a long number that cannot be turned back into the address. The same person on
the same day gives the same number, so they count once. At midnight the server throws the old
salt away and makes a new one. From then on the same person gives a different number, and
once every copy of the old salt is gone, nobody, including the person running the server, can work
out that yesterday's number and today's belong to the same person. With a replica, its last copy
goes [after about two days](privacy.md#where-an-old-salt-can-still-be).

```mermaid
flowchart LR
  P["Same person, same browser"] --> D1["Day 1: salt A"]
  P --> D2["Day 2: salt B"]
  D1 --> H1["visitor 4821..."]
  D2 --> H2["visitor 9173..."]
  D1 -.->|"salt A deleted at midnight"| X["gone"]
```

The price is that a person who comes back tomorrow counts as a new visitor tomorrow.

### The technical detail

[`visitor.Hasher`](../apps/server/internal/visitor/visitor.go) computes
`SHA-256(salt, site id, IP, user agent)` and keeps the first 63 bits as the `visitor_id`. The salt
is 32 random bytes in the `salts` table, one row per UTC day.
[`Store.SaltForDay`](../apps/server/internal/store/events.go) creates today's salt if it is
missing and deletes every other day's row in the same transaction. It never goes back a day: a
request that read the clock just before midnight but arrives after the new salt was made gets the
new salt, not a recreated old one. A salt from more than one day ahead, left by a clock that was
wrong, is replaced. It runs on the first event of
a new day and from the [maintenance loop](#at-midnight-and-in-the-background) one second after
UTC midnight, so the old salt is deleted even if no event arrives.

Some consequences worth knowing:

- The day is UTC, whatever time zone the dashboard shows.
- The site id is part of the hash, so one person on two of your sites is two unrelated visitors.
- Two people behind the same IP address with identical browsers count as one visitor. One
  person who moves from Wi-Fi to mobile data counts as two.
- The IP address used is the client address found through `PROXY_HOPS` (see
  [configuration](reference/configuration.md#network-and-proxies)). With the wrong setting, every visitor looks like
  the proxy and is counted as one.

### Visits

A visit is a run of page views and events by one visitor with no gap over 30 minutes
(`store.SessionTimeout`). The code and the `events.session_id` column call it a session.
[`InsertEvent`](../apps/server/internal/store/events.go) looks for the visitor's latest event on
the site in the last 30 minutes. If there is one, the new event joins its visit; if not, it starts
a new visit with a random id. Because the visitor id changes at UTC midnight, a visit that runs
across midnight becomes two visits by two visitors.

## What the numbers mean

The dashboard's six headline numbers are defined in
[`apps/web/src/lib/metrics.ts`](../apps/web/src/lib/metrics.ts) and computed from raw events at
query time in [`store/stats.go`](../apps/server/internal/store/stats.go). Nothing is
pre-aggregated, so every filter works on every number.

| Number | Meaning | How it is computed |
|---|---|---|
| Visitors | Distinct people in the period | Distinct `visitor_id` among the events in the range |
| Visits | Separate visits | Distinct `session_id` among the events in the range |
| Page views | Pages opened, including single-page-app navigation | Rows with `type = 'pageview'` |
| Views per visit | How much people explore | Page views divided by visits, computed in the dashboard |
| Bounce rate | Visits that saw only one page | Share of visits with at most one page view |
| Visit duration | Time spent per visit | Average of last event time minus first event time per visit; a one-page visit with no later event lasts 0 seconds |
| Conversion rate | How many reached a goal | Distinct visitors who reached the goal divided by all visitors in the period ([`store/goals.go`](../apps/server/internal/store/goals.go)) |
| Realtime visitors | Who is on the site now | Distinct visitors with an event in the last 5 minutes |

Points to keep in mind when you read the charts:

- Since visitor ids change every day, visitors over a week is close to the sum of the daily
  visitors, not the number of different people.
- In a time series, a visit counts in the bucket where it started.
- A visit that started before the chosen period is cut at the period's start.
- Breakdowns count different things per dimension: page views for pages and hostnames, visits for
  entry and exit pages, sources, UTM tags, country, browser, OS and device, and events for custom
  events and their props.
- A filter on a page selects matching page views when counting page views, and whole visits that
  viewed the page for bounce rate and duration ([`store/filter.go`](../apps/server/internal/store/filter.go)).
- A goal is checked against stored events when you look, so a new goal also covers past traffic.

## The data model

All data lives in one SQLite file. The schema is built by numbered SQL files in
[`store/migrations`](../apps/server/internal/store/migrations), applied in order at startup,
each in its own transaction, and recorded in `schema_migrations`. Migrations are append-only: a
change is a new file, never an edit to one that has run, and a
[test](development.md#tests) holds each file to its recorded hash.

```mermaid
erDiagram
  sites ||--o{ events : "receives"
  events ||--o{ event_props : "carries"
  sites ||--o{ goals : "defines"
  users ||--o{ sessions : "signs in with"
  sites {
    TEXT id PK
    TEXT name
    TEXT domain UK
    INTEGER created_at
  }
  events {
    INTEGER id PK
    TEXT site_id FK
    INTEGER ts
    TEXT type
    TEXT name
    TEXT path
    TEXT referrer_host
    TEXT country
    INTEGER visitor_id
    INTEGER session_id
  }
  event_props {
    INTEGER event_id FK
    TEXT key
    TEXT value
  }
  goals {
    INTEGER id PK
    TEXT site_id FK
    TEXT kind
    TEXT value
  }
  salts {
    TEXT day PK
    BLOB salt
  }
  users {
    INTEGER id PK
    TEXT provider_id
    TEXT login
  }
  sessions {
    BLOB token_hash PK
    INTEGER user_id FK
    INTEGER expires_at
  }
```

- **Events** also hold `hostname`, the three UTM tags, `browser`, `os` and `device`; the
  [privacy](privacy.md#what-is-stored-for-each-event) page lists every stored field.
- **Times** are UTC milliseconds. The dashboard sends its time zone with each query and the
  server buckets by local midnight, including daylight saving changes.
- **`sessions`** holds dashboard sign-ins, not visits. Visits exist only as `events.session_id`.
- **Deleting a site** deletes its events, props and goals through `ON DELETE CASCADE`.
- **Site ids** are 12 characters from an alphabet without look-alikes (no `0`/`o`, `1`/`l`).

## At midnight and in the background

A goroutine in [`maintenance.go`](../apps/server/cmd/analytics/maintenance.go) runs at startup,
every hour, and one second after each UTC midnight. Each run:

1. Creates today's salt and deletes all older ones.
2. Deletes expired dashboard sign-in sessions.
3. With `RETENTION_DAYS` set, deletes events older than that, 5,000 rows at a time so the writer
   is never held for long. By default nothing is deleted.

A failed step is logged and tried again on the next run. Deleted rows leave free pages in the
file; the size guard below counts only pages in use, so it sees the drop without a `VACUUM`.

## Durability

With a replica, an event is answered once it has been copied there, or after two seconds. This matters on Cloud Run, where an
instance has CPU only while a request is open: without the wait, an accepted event could sit on
the instance's disk until the next request, and be lost if the instance stopped.

[`deploy/docker/entrypoint.sh`](../deploy/docker/entrypoint.sh) starts the server under
Litestream when `LITESTREAM_REPLICA_URL` is set. Litestream restores the database from the replica
if the file is missing, then runs `analytics serve` as a child and replicates every change, at
least once a second. It opens a control socket, and the server gets its path as
`LITESTREAM_SOCKET`. After each insert, [`replica.Syncer`](../apps/server/internal/replica/replica.go)
asks Litestream on that socket to sync now and waits for the answer. Every other write waits the
same way: dashboard changes, sign-in and sign-out, session renewal, and each maintenance run.
A client that hangs up does not cut the wait short; it still ends after two seconds.

- Writes that arrive together share one sync, so a burst costs about one upload.
- Maintenance runs wait on a sync of their own and log a failed one as a warning: on Cloud Run a
  run on the timer often has no request open, so no CPU to upload with. The next request's sync,
  or the final one when the instance stops, replicates the change.
- Litestream gets the time limit and the server waits a second longer, so a sync that runs out of
  time is logged with Litestream's own error, which names the step that was slow.
- The write slot is released before the wait, so a slow upload does not hold up other inserts.
- After 2 seconds the server answers `202` anyway. The event is committed and Litestream's own
  interval uploads it. Failures are logged once when they start and once when they stop.
- On shutdown the server takes at most 4 seconds, leaving the rest of Cloud Run's 10 seconds for
  the final sync and for releasing the replica lease.
- With `REQUIRE_REPLICA=1`, a missing database and an empty replica stop the start instead of
  creating an empty database.

> [!WARNING]
> Without `LITESTREAM_REPLICA_URL` there is no replica: the SQLite file on the volume is the only
> copy. Back it up, as described in [self-hosting](self-hosting.md#backups-and-restore).

> [!WARNING]
> Run one instance per database. SQLite has one writer and Litestream assumes one process owns
> the replica. Two instances replicating at once, even briefly during a deploy, leave overlapping
> files in the replica that stop Litestream's compaction until they are cleaned up, and if both
> took events, one instance's data is lost. On Cloud Run, which starts the new revision before the
> old one stops, `REPLICA_LEASE=1` makes the instances take turns.

### The replica lease

With `REPLICA_LEASE=1` (a `gs://` replica), [`internal/lease`](../apps/server/internal/lease/lease.go)
keeps a small JSON object next to the replica, `<replica>.lease`, that names the instance allowed
to write. Every change to it is a conditional write on the object's generation
(`ifGenerationMatch`), so of two instances that try at once, exactly one succeeds.

- **Before the restore.** The start script runs `analytics lease acquire -- litestream restore …`.
  It waits for a free lease, so a new instance never restores a replica that another instance is
  still writing. When its write reached Cloud Storage but the answer was lost, the next try finds
  its own id in the lease and takes it again, still conditionally, instead of waiting about 35
  seconds for it to expire. The server started next adopts the lease before it opens the database.
- **While it runs.** The lease lasts 30 seconds and is renewed every few seconds. Every request
  except `/healthz`, and every maintenance run, first checks that at least 10 seconds of the lease
  are left; otherwise it renews it, and answers `503` if it cannot. An instance on Cloud Run has no
  CPU between requests, so its lease may run out while it sits idle; the next request renews it,
  unless another instance has taken it meanwhile.
- **Handover.** Revision names carry a number that grows with each deploy. An instance of a newer
  revision writes that number into the lease as a request; the holder sees it within 2 seconds,
  stops serving, waits for its last writes to reach the replica, and releases the lease. A released
  lease stays reserved for the newer revision for 20 seconds, so an instance of the old revision
  cannot take it back first.
- **Crashes.** An instance that dies holding the lease blocks the next one until the lease
  expires, plus 5 seconds for clocks that differ: at most about 35 seconds. One that finds the
  lease taken stops without writing more.

What it cannot prevent: a write whose replication timed out (answered after 2 seconds) on an
instance that loses the lease before Litestream's next upload. That write is lost. Worse, when the
old instance wakes up, for example for the shutdown signal, Litestream's background work (upload,
compaction, retention) still writes to the replica the new holder uses. With that unreplicated
write it can overwrite the holder's files with a different history. Without one it only writes
copies of what is already there. Every write waits for the replica so that the second case is the
usual one. Both are rare, and [`scripts/check-replica.sh`](../scripts/check-replica.sh) and the
replication alert catch the first.

## Bots and abuse

The event endpoint is public, so anyone can post to it. A chain of checks keeps junk out and
keeps the single database writer from being swamped. Each check is cheap and runs before the more
expensive ones.

```mermaid
flowchart TD
  A["POST /api/event"] --> B{"Over a per-address limit?"}
  B -->|yes| T["429 Too Many Requests"]
  B -->|no| C{"Server busy or database full?"}
  C -->|yes| U["503, retry in 5 seconds"]
  C -->|no| D{"Bot?"}
  D -->|yes| Q["202, not stored"]
  D -->|no| E{"Valid for this site?"}
  E -->|no| F["400 invalid event"]
  E -->|yes| G{"Visitor over limit?"}
  G -->|yes| Q
  G -->|no| H["Wait for a write slot, store"]
```

| Check | Limit | Why |
|---|---|---|
| Per peer address | 50 a second, burst 200 | The address the nearest trusted proxy saw cannot be forged. It runs first, so a flood of forged client addresses is cut off before each gets its own entry. Generous, since behind a CDN many visitors share one edge address. |
| Per client IP | 10 a second, burst 30 | A real visitor sends a handful of events per page. |
| Server-wide | `INGEST_RATE_LIMIT`, default 200 a second, burst twice that | Protects the single SQLite writer. |
| Database size | `MAX_DATABASE_MB`, default 5120 (5 GiB) | Pauses ingestion with `503` when the file is over the limit, so a flood cannot fill the disk. The size is read at most every 30 seconds, on the request that finds it stale. The dashboard keeps working. |
| Bot filter | user agent | Empty user agents, those the parser marks as bots, and a list of markers such as `bot`, `crawl`, `headless`, `curl/` and `python-requests` ([`bots.go`](../apps/server/internal/ingest/bots.go)). |
| Per visitor | 1 a second, burst 60 | A script replaying one visitor cannot inflate counts, and gets `202` so it sees no difference. |
| Write slots | 32, wait up to 2 seconds | More concurrent inserts would only queue on SQLite's lock. |

Rate limiters key on parsed IP addresses (`httpx.ClientIP`, `httpx.PeerIP`), never on header
text. An IPv6 address counts as its whole /64 network, which one customer can move around in. They bound their own memory without a background goroutine. Site lookups go through a small
in-memory cache that also remembers unknown ids for a minute, so junk ids do not reach the
database. An id that does not have the shape of a generated one is turned away before the cache,
so long junk ids cannot fill memory. Rejections are logged with the reason, the status, the Origin's hostname and the site
id, never the IP address or user agent; floods log at `DEBUG`. Spam that got through can be
removed afterwards in the site's settings or with `analytics events purge` (see the [CLI reference](reference/cli.md#events-purge)).

## Dashboard sign-in

Only people you list can open the dashboard, and they sign in with their GitHub account. There
are no passwords. Every signed-in person can see and change every site: the dashboard is meant
for one person or one team.

```mermaid
sequenceDiagram
  participant B as Browser
  participant S as Server
  participant G as GitHub
  B->>S: GET /api/auth/github/login
  S-->>B: state cookie, redirect to GitHub
  B->>G: sign in and approve
  G-->>B: redirect to callback with code
  B->>S: GET /api/auth/github/callback
  S->>G: exchange code, read user id and login
  S->>S: check allowlist, create session
  S-->>B: __session cookie, redirect to dashboard
```

How it is protected, in [`internal/auth`](../apps/server/internal/auth/auth.go):

- **OAuth with PKCE.** The state and the PKCE verifier travel in the `__session` cookie for at
  most 10 minutes. No GitHub scope is requested; only the public id and login are read, and the
  access token is used once and discarded.
- **Allowlist.** `ALLOWED_GITHUB_USERS` lists `login` or `login:id` entries. The first sign-in of
  an account needs the `login:id` form; after that the login is bound to GitHub's stable account
  id, so nobody can take over a renamed or released username. The first sign-in under a new login,
  after a rename at GitHub, needs the `login:id` form too, so an account cannot rename itself onto
  an entry that names no id.
- **Sessions.** The token is 32 random bytes in an `HttpOnly`, `SameSite=Lax` cookie, `Secure`
  when `PUBLIC_URL` is `https`. Only its SHA-256 hash is stored. A session lasts 7 days without
  use, is extended at most once a day while in use, and ends 30 days after sign-in whatever happens.
- **Checked on every request.** Removing someone from the allowlist signs them out at once on
  every device. `analytics sessions revoke` does the same from the command line.
- **One cookie name.** The cookie is called `__session` because Firebase Hosting forwards no
  other cookie to Cloud Run.
- **Cross-origin check.** Every dashboard and sign-in route goes through Go's
  `http.CrossOriginProtection`, which refuses state-changing requests a browser marks as coming
  from another site. Requests with a body must also be `application/json`
  ([`httpx.ReadJSON`](../apps/server/internal/httpx/json.go)), which a cross-site form cannot send.
- **Sign-in rate limits.** 5 a second (burst 30) per client and 20 a second (burst 100) per peer
  address, so the public sign-in routes cannot be used to hammer GitHub or the session table.
  `GET /api/auth/config` and `GET /api/auth/me` are left out: the dashboard reads them on every
  page load, and people sharing one address would otherwise run out of the limit just by using it.
- **Security headers.** API responses forbid framing, scripts and referrers. The embedded
  dashboard sends its own Content-Security-Policy, the same as production's Firebase Hosting
  config. HSTS is sent when `PUBLIC_URL` is `https`.

`DEV_LOGIN=1` signs everyone in as `dev` for local development. The server refuses it unless
`PUBLIC_URL` is on localhost and GitHub sign-in is off, and its sign-in routes answer only
requests from the same machine, and none that a proxy has forwarded for someone else. Setting up the GitHub OAuth app is in
[self-hosting](self-hosting.md#create-a-github-oauth-app).

## The Go packages

Each package in [`apps/server/internal`](../apps/server/internal) does one job.

| Package | Does |
|---|---|
| [`cmd/analytics`](../apps/server/cmd/analytics) | The binary: `serve` and the admin commands, logging, the maintenance loop |
| [`server`](../apps/server/internal/server/server.go) | Routes, rate limits for sign-in, the size guard, security headers, the cross-origin check |
| [`ingest`](../apps/server/internal/ingest/ingest.go) | `POST /api/event`: limits, bot filter, validation, building the event |
| [`visitor`](../apps/server/internal/visitor/visitor.go) | The daily salted visitor hash |
| [`store`](../apps/server/internal/store/store.go) | SQLite: migrations, events and visits, sites, goals, users, statistics queries |
| [`replica`](../apps/server/internal/replica/replica.go) | Asks Litestream to sync and waits for it |
| [`auth`](../apps/server/internal/auth/auth.go) | GitHub sign-in, sessions, the allowlist |
| [`api`](../apps/server/internal/api/api.go) | The dashboard API: sites, goals, stats, breakdowns, export, purge |
| [`web`](../apps/server/internal/web/web.go) | Serves the embedded dashboard with the same headers as Firebase Hosting |
| [`script`](../apps/server/internal/script/script.go) | Serves the embedded tracking script, gzipped, with an ETag |
| [`geo`](../apps/server/internal/geo/geo.go) | Country lookup in a local MaxMind-format file (DB-IP Lite in the image) |
| [`httpx`](../apps/server/internal/httpx/httpx.go) | Client IP, rate limiter, JSON helpers |
| [`text`](../apps/server/internal/text/text.go) | Cleans and cuts strings from browsers |
| [`config`](../apps/server/internal/config/config.go) | Reads environment variables ([configuration](reference/configuration.md)) |
| [`devdata`](../apps/server/internal/devdata/devdata.go) | Synthetic traffic for `make dev` |

## Design choices

**SQLite instead of Postgres.** Analytics for a handful of sites is a modest write load, and one
file needs no database server, no network hop and no credentials. Backup is a copy of the file.
The cost: one machine, one writer, and no scaling out.

**Litestream instead of a managed database.** It turns a local file into a durable one by copying
it to object storage, which is cheap and needs no database server. The cost: an
extra process in the container, a 2-second window where an event can be stored but not yet
replicated, and the rule of exactly one instance.

**One writer.** The store has one write connection and a separate read-only pool of four, so a
slow dashboard query never blocks an incoming event. A small pool of its own keeps site and session
lookups and the health check quick while reports run. The cost: writes queue, which is why there
are write slots and a server-wide limit.

**A daily salted hash instead of cookies.** Nothing is stored on the visitor's device, no personal
identifier is kept, and nobody can follow a person from one day to the next. The
cost: returning visitors cannot be told apart from new ones, and counts across days are higher
than the number of people. See [privacy](privacy.md).

**Raw events, no rollups.** Every number is computed from the stored events when you look, so any
filter combination works and a new goal covers the past. The cost: queries get slower as events
pile up; rollup tables would be the answer if that ever matters.

**Go standard library routing.** `net/http` route patterns and `http.CrossOriginProtection` do
what a framework would, with nothing to update or audit. The cost: some hand-written plumbing,
such as the JSON 404 fallback.

**Pure Go, no CGO.** SQLite comes from `modernc.org/sqlite`, a translation to Go. The binary cross
compiles for any platform with plain `go build` and runs on a minimal image. The cost: the driver
can be slower than the C library.

**One binary that serves the dashboard too.** The dashboard and tracking script are embedded, so
`docker compose up` gives a working system on one origin, with no CORS and no second server. The
cost: a dashboard change means a new server build. Production still puts Firebase Hosting in
front as a CDN.

**GitHub sign-in only.** No passwords to store, reset or leak. The cost: you need a GitHub
account. The `auth.Provider` interface leaves room for OIDC later.

**Silent `202` for bots.** A bot, or one visitor sending too much, gets the same answer whether
its event was stored or not, so it cannot tune itself to get through. Floods from one address
still get `429` and an overloaded server `503`. The cost: a misconfigured client gets no error
either; the logs at `DEBUG` show why.

## Out of scope (and why)

Things this project does not do on purpose.

- **Cookies or storage on tracked sites.** The script reads `localStorage` only for the
  `mlz_ignore` opt-out. Counting without them is the point of the project.
- **Following a person across days.** The salt is deleted every day, so this cannot be added
  without changing the privacy promise.
- **Fingerprinting.** The script sends no screen size, fonts, language or other device detail;
  the hash uses only what every request carries, and only for one day.
- **City or region.** Only the country is looked up, from a local file. No IP address leaves the
  server.
- **Full URLs and query strings.** Only the path, UTM tags and the referrer's host are kept;
  query strings can carry personal data and tokens.
- **A tracking pixel.** An image request carries no `Origin` to check against the site, and image
  proxies hide the details that make the numbers useful. It was built and removed.
- **Multi-tenant hosting.** There is no public sign-up and no per-site permissions. Every
  allowlisted user sees every site. Host one instance per team.
- **Public share links.** Every reader is a signed-in user; a token-based read path would add an
  unauthenticated surface with no one to serve. The public demo (`DEMO=1`) is not one: it is a
  separate instance whose database holds only made-up sites, with no sign-in at all, and whose
  file it opens immutable.
- **Several instances.** SQLite and Litestream assume one writer. Scaling up the one machine is
  the way to grow.
