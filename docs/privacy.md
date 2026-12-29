# Privacy

This page lists everything the server keeps about the people who visit a tracked site, what it
never keeps, what ends up in its logs, and how long data lives. It is for site owners who need to
write a privacy notice or answer a question, and for anyone who wants to check the claims. Every
statement here comes from the code, with a link where you can check it.

The goal is to answer "how many people read what" without being able to follow one person. The
tracking script sets no cookies and stores nothing in the visitor's browser.

On this page:

- [What is stored for each event](#what-is-stored-for-each-event)
- [What is never stored](#what-is-never-stored)
- [The daily salt](#the-daily-salt)
- [Dashboard users and the session cookie](#dashboard-users-and-the-session-cookie)
- [Logs](#logs)
- [Retention and deletion](#retention-and-deletion)
- [Third parties](#third-parties)
- [What to tell your visitors](#what-to-tell-your-visitors)

## What is stored for each event

Each page view or event is one row in the `events` table
([migration 0001](../apps/server/internal/store/migrations/0001_init.sql)). The server builds it
in [`ingest/event.go`](../apps/server/internal/ingest/event.go).

| Field | Example | Where it comes from | Why |
|---|---|---|---|
| `ts` | `1796376600000` | The server's clock when the event arrives | Charts over time |
| `type`, `name` | `event`, `signup` | `pageview`, or the event name you send (cut to 64 bytes) | Count page views and events |
| `hostname` | `blog.example.com` | The page URL, lowercased, `www.` removed | Sites with subdomains |
| `path` | `/pricing` | The page URL's path, cut to 1024 bytes. No query string, no fragment, except a hash-router route (`/#/docs`) | Top pages, goals |
| `referrer_host` | `news.ycombinator.com` | The referrer's hostname, only when it is another site | Where visitors come from |
| `utm_source`, `utm_medium`, `utm_campaign` | `newsletter`, `email`, `Spring` | The page URL's `utm_*` tags, cut to 256 bytes | Campaigns |
| `country` | `NO` | Two-letter code looked up from the IP address in a local file. No city or region | Where visitors are |
| `browser`, `os`, `device` | `Firefox`, `macOS`, `mobile` | Parsed from the user agent: a name from a fixed list, no version; empty when unknown | What visitors use |
| `visitor_id` | a 63-bit number | Hash of the daily salt, site id, IP address and user agent ([`visitor`](../apps/server/internal/visitor/visitor.go)) | Count unique visitors for one day |
| `session_id` | a 63-bit number | Random; reused while the visitor's last event is under 30 minutes old ([`store/events.go`](../apps/server/internal/store/events.go)) | Count visits, bounce rate, visit duration |

Custom event properties go in `event_props` (event id, key, value): at most 20 per event, keys cut
to 64 bytes and values to 256 bytes. Numbers and booleans are stored as text. The automatic
`outbound-link` event keeps only the origin and path of the link (`https://github.com/mlz`); the
tracker strips the rest, and the server strips it again.

Before anything is stored, the server removes control characters, invalid UTF-8, text-direction
marks and overrides, and invisible characters such as zero-width spaces from every string
([`text`](../apps/server/internal/text/text.go)), so a stored value cannot break a log line,
reorder text in the dashboard, or pass for another value that looks the same.

> [!WARNING]
> Event names and properties are stored as you send them. Never put personal data in them: no
> email addresses, names, or user ids. The server cannot tell that a value identifies someone.

## What is never stored

| Never stored | What happens instead |
|---|---|
| IP address | Used in memory for the visitor hash and the country lookup. Rate limiters keep it in memory as a key until the entry is swept or the server restarts; it is never written to disk |
| User agent | Used in memory for the bot filter, browser/OS/device and the visitor hash, then dropped |
| Query strings | The tracker sends only `utm_*` tags; the server reads them into their own fields |
| Fragments (`#section`) | Not sent unless `data-hash="true"`; even then only a route such as `#/docs` is kept, without its own query |
| Referrer path and query | The tracker sends only the referrer's scheme and host |
| Cookies or browser storage | The script sets none. It reads one `localStorage` key, `mlz_ignore`, to let you [exclude yourself](tracking.md#exclude-yourself) |
| Anything that links days or sites | The salt changes daily and the site id is part of the hash |

Requests from bots are answered but nothing is stored
([`ingest/bots.go`](../apps/server/internal/ingest/bots.go)).

A browser with [Global Privacy Control](https://globalprivacycontrol.org/) turned on sends
nothing at all: the script checks `navigator.globalPrivacyControl` and stays quiet. A site cannot
turn this off. Do Not Track is honoured only on sites that ask for it with `data-respect-dnt="true"`
([tracking](tracking.md#exclude-yourself)).

## The daily salt

The `salts` table holds one random 32-byte salt and the UTC day it belongs to. When a new UTC day
starts, the server creates a new salt and deletes every other one in the same transaction
([`Store.SaltForDay`](../apps/server/internal/store/events.go)). It never recreates a salt for a
day that has ended, and it replaces one from more than a day ahead, made while the clock was
wrong. SQLite overwrites deleted rows
with zeros (`secure_delete`), so the old salt does not linger in free space in the database
file. The server's maintenance run does this just after midnight UTC, even when no event arrives
([`maintenance.go`](../apps/server/cmd/analytics/maintenance.go)).

Without yesterday's salt, nobody can recompute yesterday's visitor ids, so the same person cannot
be linked across days and the IP address cannot be recovered from the hash. The cost: a person who
comes back tomorrow counts as a new visitor. [How it works](how-it-works.md#visitors-and-visits) explains what that
means for the numbers.

### Where an old salt can still be

A deleted salt is gone from the database file at once, but copies of the file outlive it for a
while. Whoever can read one of them can recompute that day's visitor ids, and by trying every IP
address, find the address behind one. Protect them as you protect the database.

| Copy | How long yesterday's salt can survive in it |
|---|---|
| The write-ahead log (`analytics.db-wal`) next to the database | Until later writes overwrite its older frames, usually minutes |
| The Litestream replica | About two days: Litestream takes a snapshot every 24 hours and keeps each for 24 hours |
| Backups written by [`backup.sh`](../deploy/docker/backup.sh) | Never: it removes the salts from every copy before upload ([`db strip-salts`](reference/cli.md#db-strip-salts)) |
| A copy you make yourself, such as a file copied from the volume | As long as you keep it. Run `analytics db strip-salts -path FILE` on it first |

Restoring a backup without a salt costs a little accuracy: the server creates a new salt, and
visitors already counted that day are counted again.

## Dashboard users and the session cookie

Tracked sites get no cookies. The dashboard sets one, `__session`, for people who sign in
([`auth`](../apps/server/internal/auth/auth.go)). It is `HttpOnly`, `SameSite=Lax`, and `Secure`
when the dashboard runs on `https`. During sign-in the same cookie holds the short-lived OAuth
state; the name is fixed because Firebase Hosting forwards no other cookie.

| Table | Holds | Why |
|---|---|---|
| `users` | Provider (`github`), the account's numeric id and username, first and last sign-in time | Match a sign-in to the allowlist, and survive a username change |
| `sessions` | A SHA-256 hash of the session token, the user, when it was created and when it expires | Keep you signed in; a database leak does not leak usable tokens |

No passwords, email addresses or GitHub access tokens are stored; the access token is used once to
read the username and then discarded. A session lasts 7 days without use and renews while used,
for at most 30 days. `analytics sessions revoke` ends sessions at once; see the
[CLI reference](reference/cli.md#sessions-revoke).

## Logs

The server writes JSON lines to standard output. It has no access log: it does not log each
request, and never logs an IP address or a user agent.

| Logged | Contains |
|---|---|
| A rejected event | The reason, the HTTP status, the hostname from the `Origin` header and the site id. Floods (rate limits, bots) only at `LOG_LEVEL=debug` |
| A sign-in, a refused sign-in, a revoked session | The provider and the username; for a first sign-in that the allowlist refuses, also the account id |
| A change made in the dashboard | The username and what changed (sites, goals, purged events) |
| Start-up, errors, retention runs | Configuration (without secrets), error messages, number of events deleted |

If a request crashes, the server logs the route and the error, not the client's address
([`recoverPanics`](../apps/server/internal/server/server.go)).

A reverse proxy or hosting platform in front of the server may log IP addresses in its own access
logs. Check or turn off those logs if you want no IP addresses anywhere.

## Retention and deletion

Events are kept forever by default. Set `RETENTION_DAYS` to delete older events (see
[configuration](reference/configuration.md#storage-and-retention)). The maintenance run checks at start-up, every hour
and just after midnight UTC. It also deletes expired dashboard sessions.

| To delete | Do this |
|---|---|
| A whole site, its events and goals | **Site settings, Delete site** in the dashboard |
| Events in a time range, optionally one path | `analytics events purge -site ID -from 2026-11-01 -to 2026-11-02 [-path /x]`, Settings → Delete events in the dashboard, or `POST /api/sites/{id}/purge` ([API](reference/api.md#deleting-events)) |
| Events older than N days | `RETENTION_DAYS` |

Deletion is not instant everywhere: replicas and backups keep older copies until their own
retention removes them. A visitor cannot ask for "their" events, because nothing stored can be tied
to them: the visitor id cannot be recomputed after the day ends.

CSV exports from the dashboard contain the same totals the dashboard shows, per value or per time
bucket. They never contain single events or visitor ids.

## Third parties

- **Country lookup** reads a local DB-IP Lite file (CC BY 4.0) that the Docker image downloads
  when it is built. No IP address leaves the server.
- **The tracking script** talks only to your analytics server. It loads nothing else.
- **Sign-in** goes through GitHub OAuth; GitHub sees who signs in to the dashboard, not your
  visitors.
- **The landing page and the public demo** count their own visitors with this tracking script
  when `TRACKER_SCRIPT_URL` is set, and only then. The signed-in dashboard never loads it, so
  what dashboard users look at is not recorded.
- **The mlz.no deployment** runs on Google Cloud; see [deploy/gcp](../deploy/gcp/README.md) for
  where data and logs live there. Cloud Run's own request log, which holds the client's IP address
  and user agent, is dropped before Cloud Logging stores it
  ([logs](../deploy/gcp/README.md#logs)).

## What to tell your visitors

This is not legal advice. Check the rules that apply to you. You can adapt this paragraph:

> We count visits to this site with a self-hosted analytics tool. It sets no cookies and stores no
> IP addresses. For each page view it stores the page, the site that linked to it, the country,
> and the browser, operating system and device type. To count unique visitors it keeps a one-way
> code that changes every day, so we cannot recognise you from one day to the next. We do
> not sell it or share it. [If a hosting or backup provider stores it for you: It is stored for us by
> NAME.] [If you set RETENTION_DAYS: It is deleted after
> N days.]
