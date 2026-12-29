# API reference

This page lists every web address the analytics server answers, what to send it and what comes
back. It is for developers who build on the API, debug the dashboard or want to know what a
status code means; if you only use the dashboard, you do not need it.
Only `/api/event` and `/api/script.js` are [stable](../versioning.md); the rest serves the dashboard
and can change in any version.

The server has two kinds of endpoints. Public ones take events from the tracking script and
serve the script itself. Dashboard ones need a signed-in user and return sites and statistics as
JSON. The dashboard's own typed client is
[`apps/web/src/lib/api.ts`](../../apps/web/src/lib/api.ts), and the routes are wired in
[`internal/server`](../../apps/server/internal/server/server.go).

On this page:

- [All endpoints](#all-endpoints)
- [Authentication and the cross-origin check](#authentication-and-the-cross-origin-check)
- [Sign-in endpoints](#sign-in-endpoints)
- [Common query parameters](#common-query-parameters)
- [Filters](#filters)
- [Sites](#sites)
- [Statistics](#statistics)
- [Breakdown dimensions](#breakdown-dimensions)
- [Export](#export)
- [Goals](#goals)
- [Deleting events](#deleting-events)
- [The event endpoint](#the-event-endpoint)
- [Other public endpoints](#other-public-endpoints)
- [Limits](#limits)
- [Errors](#errors)

## All endpoints

| Method | Path | Sign-in | What it does |
|---|---|---|---|
| `POST` | [`/api/event`](#the-event-endpoint) | no | Records a page view or a custom event (the tracking script calls it) |
| `OPTIONS` | `/api/event` | no | CORS preflight |
| `GET` | [`/api/script.js`](#get-apiscriptjs) | no | The tracking script |
| `GET` | [`/healthz`](#get-healthz) | no | Health check |
| `GET` | [`/api/auth/config`](#sign-in-endpoints) | no | Which sign-in options exist |
| `GET` | `/api/auth/{provider}/login` | no | Starts sign-in |
| `GET` | `/api/auth/{provider}/callback` | no | Where the provider sends the browser back |
| `GET` | `/api/auth/me` | yes | The signed-in user |
| `POST` | `/api/auth/logout` | no | Signs out |
| `GET` | [`/api/sites`](#sites) | yes | Lists sites |
| `POST` | `/api/sites` | yes | Creates a site |
| `GET` | `/api/sites/{id}` | yes | Reads one site |
| `PATCH` | `/api/sites/{id}` | yes | Renames a site or changes its domain |
| `DELETE` | `/api/sites/{id}` | yes | Deletes a site and all its data |
| `GET` | [`/api/sites/{id}/stats`](#get-apisitesidstats) | yes | Totals and a time series |
| `GET` | [`/api/sites/{id}/breakdown`](#get-apisitesidbreakdown) | yes | Top values of one dimension |
| `GET` | [`/api/sites/{id}/heatmap`](#get-apisitesidheatmap) | yes | Traffic by weekday and hour |
| `GET` | [`/api/sites/{id}/realtime`](#get-apisitesidrealtime) | yes | Visitors in the last minutes |
| `GET` | [`/api/sites/{id}/export`](#export) | yes | A breakdown or time series as CSV |
| `POST` | [`/api/sites/{id}/purge`](#deleting-events) | yes | Deletes events in a time window |
| `GET` | [`/api/sites/{id}/goals`](#goals) | yes | Lists goals |
| `POST` | `/api/sites/{id}/goals` | yes | Creates a goal |
| `DELETE` | `/api/sites/{id}/goals/{goalId}` | yes | Deletes a goal |
| `GET` | [`/api/sites/{id}/goals/stats`](#get-apisitesidgoalsstats) | yes | Conversions for every goal |
| `GET` | [any other path outside `/api`](#other-public-endpoints) | no | The dashboard, when it is built into the binary |

Every `GET` route also answers `HEAD`.

## Authentication and the cross-origin check

There are no API keys. The dashboard endpoints need the session cookie `__session`, which the
server sets when you sign in. It is `HttpOnly`, `SameSite=Lax`, and `Secure` when `PUBLIC_URL`
is `https`. The cookie has this name because Firebase Hosting, which sits in front of the
reference deployment, forwards no other cookie.

A session lasts 7 days without use. A request at least a day after the session was last extended
extends it to 7 days from that request and sends a new cookie, but never past 30 days after the sign-in, so a
leaked cookie cannot be kept alive for ever. The allowlist (`ALLOWED_GITHUB_USERS`, see
[configuration](configuration.md#sign-in)) is checked on every request: a user who has been
removed gets `401` and all their sessions are deleted.

Every dashboard request, and every request under `/api/auth/`, passes these checks in order:

| Check | Rule | Otherwise |
|---|---|---|
| Cross-origin (CSRF) | A `POST`, `PATCH` or `DELETE` must come from the dashboard itself: `Sec-Fetch-Site` is `same-origin` or `none`; or, when the browser sends no `Sec-Fetch-Site`, `Origin` is missing or its host equals `Host`. An `Origin` equal to `PUBLIC_URL` is always allowed. `GET`, `HEAD` and `OPTIONS` are not checked. Tools such as curl send neither header and pass. | `403 {"error":"cross-origin request"}` |
| Session | A valid `__session` cookie whose user is still on the allowlist. Not needed for `/api/auth/config`, `/api/auth/logout` and the login and callback routes. | `401 {"error":"not signed in"}` |
| JSON body | A request with a body sends `Content-Type: application/json` and exactly one JSON object, with no unknown fields, of at most 64 KiB. | `400` |

The cross-origin check stops another website from making a signed-in browser change data. It
is Go's [`http.CrossOriginProtection`](https://pkg.go.dev/net/http#CrossOriginProtection). The
JSON content type is a second layer: an HTML form on another site cannot send it, and a script
on another site would need a CORS preflight that the server never approves. `PUBLIC_URL` is
trusted by name because behind a proxy the `Host` header can be a different address. Why the
dashboard works this way is explained in [how it works](../how-it-works.md#dashboard-sign-in).

### Calling the API from a shell

Locally, with `make dev` running, sign in as the dev user into a cookie jar and use it:

```sh
curl -s -c jar -b jar -L -o /dev/null http://localhost:8080/api/auth/dev/login
curl -s -b jar http://localhost:8080/api/auth/me
curl -s -b jar http://localhost:8080/api/sites
curl -s -b jar "http://localhost:8080/api/sites/<id>/stats?from=2026-11-01&to=2026-11-07&tz=Europe/Oslo"
```

Against a real server, sign in with the browser, copy the `__session` cookie from the developer
tools and pass it with `-b "__session=<value>"`. Treat the value like a password.

## Sign-in endpoints

| Method | Path | Response |
|---|---|---|
| `GET` | `/api/auth/config` | `200 {"providers": ["github"], "public_url": "https://analytics.example.com", "signed_in": false}`. `providers` is `["github"]`, `["dev"]` with `DEV_LOGIN=1`, or `[]` when sign-in is off. The dashboard starts sign-in at `<public_url>/api/auth/<provider>/login`, so it also works when the dashboard was opened on another host name. `signed_in` says whether the request's session would be accepted (always `true` on the demo); the landing page reads it instead of calling `/api/auth/me`, whose `401` browsers log as an error. `demo_url`, `tracking` and `tracker_origin` are present when `DEMO_URL`, `TRACKER_SCRIPT_URL` and `TRACKER_ORIGIN` are set. |
| `GET` | `/api/auth/github/login` | `302` to GitHub (OAuth with PKCE). Starting a sign-in ends any session the browser already has. A link from another site or another subdomain (`Sec-Fetch-Site` is `cross-site` or `same-site`) that arrives with a session goes to the dashboard instead, so it cannot sign you out. |
| `GET` | `/api/auth/github/callback` | `302` to `PUBLIC_URL/` with a new session cookie, or to `PUBLIC_URL/?auth_error=<code>`. Register this URL in the GitHub OAuth app. |
| `GET` | `/api/auth/dev/login`, `/api/auth/dev/callback` | Only with `DEV_LOGIN=1`: signs in as `dev` without a provider. `403` unless the request comes from the same machine, also when a proxy there forwards it. |
| `GET` | `/api/auth/me` | `200 {"login": "octocat", "provider": "github"}`, or `401`. On the demo it also has `"demo": true`, which the dashboard uses to hide every control that would change something. |
| `POST` | `/api/auth/logout` | `204`. Deletes the session and clears the cookie. Subject to the cross-origin check. |

The login and callback routes exist only for the provider that is turned on; the others are
`404`. Sign-in must be completed within 10 minutes. The `auth_error` codes are:

| Code | Means |
|---|---|
| `state` | The sign-in took longer than 10 minutes, or the request was forged or replayed |
| `denied` | The user cancelled at GitHub |
| `not_allowed` | The user is not on the allowlist, or signs in for the first time with an entry that has no account id |
| `conflict` | The username is already bound to a different GitHub account |
| `failed` | GitHub or the server failed |

## Common query parameters

The `stats`, `breakdown`, `heatmap`, `goals/stats` and `export` endpoints share these. The code
is [`internal/api/period.go`](../../apps/server/internal/api/period.go) and
[`internal/api/stats.go`](../../apps/server/internal/api/stats.go).

| Parameter | Default | Meaning |
|---|---|---|
| `from` | today in `tz` | First day, `YYYY-MM-DD`, inclusive |
| `to` | `from` | Last day, `YYYY-MM-DD`, inclusive. Not before `from`; the range is at most 1830 days (five years) |
| `tz` | `UTC` | An IANA time zone such as `Europe/Oslo`. Days, weeks and months start at local midnight, so a day with a clock change has 23 or 25 hours |
| `interval` | from the range length | Bucket size of a time series: `hour`, `day`, `week` (from Monday) or `month`. Used by `stats` and the time series export |
| `compare` | none | `previous` or `year`; see [comparison](#comparison) |
| `f` | none | A filter, `dim:op:value`. Repeat it to combine filters with AND. See [filters](#filters) |

Without `interval`, a range of up to 2 days gets `hour`, up to 93 days gets `day`, and anything
longer gets `month`. `hour` allows at most 7 days and `day` at most 400, because longer series
would be thousands of points that no chart can show.

### Comparison

Every summary comes with the same numbers for a comparison period, so the dashboard can show a
change.

| `compare` | Comparison period |
|---|---|
| none or `previous` | The period of the same length just before `from`. A range of whole calendar months compares with the same number of months before it, so November compares with October. |
| `year` | The same dates one year earlier |

While the period is still running, the comparison totals stop at the same point: at 10:00, today
is compared with yesterday up to 10:00. The comparison time series is always whole.

Without `compare`, responses still hold the previous-period totals (`previous` in `stats`,
`previous_*` in `goals/stats`), but no comparison time series, no per-row `previous_visitors`
in breakdowns, and no `compare` field.

## Filters

A filter is the query parameter `f` with the value `dim:op:value`, such as
`f=country:is:NO` or `f=path:contains:/blog`. The value is everything after the second colon,
so it may contain colons. URL-encode it as you would any query value. Up to 10 filters are
allowed, and all of them must match.

| `op` | Matches |
|---|---|
| `is` | The exact value |
| `is_not` | Anything but the value |
| `contains` | The value anywhere inside, ignoring case for the letters A to Z |

| `dim` | Filters on | Applies to |
|---|---|---|
| `path` | Page path | Page views of that page; for visit metrics, whole visits that viewed it |
| `hostname` | Host name of the page | As `path` |
| `entry` | First page of the visit | Whole visits |
| `exit` | Last page of the visit | Whole visits |
| `referrer` | Host name of the referrer, `""` for direct | Whole visits, by their first page view |
| `utm_source` | `utm_source` tag | Whole visits, by their first page view |
| `utm_medium` | `utm_medium` tag | Whole visits, by their first page view |
| `utm_campaign` | `utm_campaign` tag | Whole visits, by their first page view |
| `country` | Two-letter country code | Every row of the visitor |
| `browser` | Browser name | Every row of the visitor |
| `os` | Operating system | Every row of the visitor |
| `device` | Device type | Every row of the visitor |
| `event` | Custom event name | Whole visits in which the event happened |

With `is_not`, page and event filters keep the visits that contain no matching page view or
event. Filters on `prop_key` and `prop` are not supported. How visits are counted is explained
in [how it works](../how-it-works.md#visitors-and-visits).

## Sites

A site object looks like this, in every response that returns one:

```json
{
  "id": "k3f9c7a2bq4x",
  "name": "My blog",
  "domain": "example.com",
  "created_at": "2026-11-01T09:00:00.123Z",
  "first_event_at": "2026-11-01T09:04:12Z",
  "last_event_at": "2026-11-12T17:58:03.12Z"
}
```

`first_event_at` and `last_event_at` are the oldest and newest stored events, and `null` while
the site has none. The dashboard shows its setup screen instead of empty charts until
`first_event_at` is set, so polling `GET /api/sites/{id}` is how it notices the first event.
Deleting events can make both `null` again.

| Method and path | Body | Success | Errors |
|---|---|---|---|
| `GET /api/sites` | | `200`, an array of sites | |
| `POST /api/sites` | `{"name": "My blog", "domain": "example.com"}` | `201`, the site | `400` invalid body, missing domain or not a host name; `409` domain already added |
| `GET /api/sites/{id}` | | `200`, the site | `404` |
| `PATCH /api/sites/{id}` | `{"name": "…", "domain": "…"}`, either field optional | `200`, the site | as `POST`, plus `404` |
| `DELETE /api/sites/{id}` | | `204` | `404` |

- `domain` is cleaned before it is stored: the scheme, path, port and a leading `www.` are
  removed, letters are lowercased, and international names are stored in punycode. A name whose
  punycode would itself be rejected, such as `ℵʆ.com`, is rejected. It must contain a dot (`localhost` and names ending in `.localhost` excepted), so `no` cannot match
  every Norwegian site. Events from subdomains of the domain count for the site.
- `name` is trimmed and cut to 100 bytes. On `POST`, empty or absent means the domain.
- `PATCH` changes only the fields you send. An empty `domain` keeps the current one; an empty
  `name` becomes the domain.
- `DELETE` removes the site **with all its events and goals**. There is no undo except a backup.
- Creating, changing and deleting sites is logged with the signed-in user.

Every signed-in user can see and change every site.

## Statistics

All statistics endpoints return `404 {"error":"site not found"}` for an unknown site, `400` with
a message for a bad parameter, and `500` if the queries take longer than 10 seconds.

The numbers (visitors, visits, page views, bounce rate, visit duration, conversion rate) are
defined in [how it works](../how-it-works.md#what-the-numbers-mean). In short: `bounce_rate` is the share of visits
with at most one page view, from 0 to 1, and `avg_duration` is seconds per visit.

### `GET /api/sites/{id}/stats`

Parameters: the [common ones](#common-query-parameters).

```json
{
  "period": { "from": "2026-12-03", "to": "2026-12-04", "tz": "Europe/Oslo", "interval": "day" },
  "summary": { "pageviews": 78, "visitors": 26, "visits": 35, "bounce_rate": 0.457, "avg_duration": 127.1 },
  "previous": { "pageviews": 61, "visitors": 22, "visits": 30, "bounce_rate": 0.5, "avg_duration": 98.4 },
  "timeseries": [
    { "t": "2026-12-03T00:00:00+01:00", "pageviews": 51, "visitors": 16, "visits": 20, "bounce_rate": 0.3, "avg_duration": 160.6 },
    { "t": "2026-12-04T00:00:00+01:00", "pageviews": 27, "visitors": 10, "visits": 15, "bounce_rate": 0.667, "avg_duration": 82.5 }
  ],
  "previous_timeseries": [ "only with compare: the same shape, one bucket per bucket above" ],
  "compare": { "from": "2026-12-01", "to": "2026-12-02", "tz": "Europe/Oslo", "interval": "day" }
}
```

- `period` echoes the period after defaults, including the chosen `interval`.
- `summary` is the period, `previous` the comparison period.
- `timeseries` has one bucket per interval, starting at `t` in `tz`. A visit counts in the
  bucket in which it started. Visitors are distinct per bucket, so the buckets do not add up to
  the summary.
- `previous_timeseries` and `compare` appear only with `compare`. The comparison buckets are
  matched to the current ones by position, cut or padded with empty buckets to the same length.

### `GET /api/sites/{id}/breakdown`

The top values of one dimension, sorted by visitors, then by count, then by value.

| Parameter | Meaning |
|---|---|
| `dim` | Required. One of the [breakdown dimensions](#breakdown-dimensions) |
| `event` | Required for `dim=prop_key` and `dim=prop`: the custom event name |
| `key` | Required for `dim=prop`: the property key |
| `limit` | Rows to return, 1 to 1000. Default 10 |
| `metrics` | `full` adds `visits`, `bounce_rate` and `avg_duration` to each row. Ignored for `prop_key` and `prop` |
| common | `from`, `to`, `tz`, `f`, `compare` |

```json
[
  { "value": "news.ycombinator.com", "visitors": 13, "count": 17, "visits": 17, "bounce_rate": 0.353, "avg_duration": 162.9, "previous_visitors": 9 },
  { "value": "", "visitors": 10, "count": 11, "visits": 11, "bounce_rate": 0.727, "avg_duration": 37, "previous_visitors": 12 }
]
```

- `count` is page views, visits or events, depending on the dimension (see the table below).
- With `metrics=full`, the visit metrics cover the visits that include the value: for a page,
  visits that viewed it; for an event, visits in which it happened.
- With `compare`, `previous_visitors` is the value's visitors in the comparison period.

### `GET /api/sites/{id}/heatmap`

Traffic by weekday and hour of day in `tz`, for the period and filters. `compare` and
`interval` are checked but do not change the result.

```json
{
  "visitors":  [[0, 0, 1, "… 24 numbers, one per hour …"], "… 7 rows, Monday first …"],
  "pageviews": [[0, 0, 3, "…"], "…"]
}
```

Visitors are counted as distinct within each hour, then summed into the cell.

### `GET /api/sites/{id}/realtime`

Who is on the site now. Takes no period, filter or comparison.

| Parameter | Meaning |
|---|---|
| `detail` | Any value, such as `detail=1`, adds the last 30 minutes in detail |

```json
{
  "visitors": 4,
  "recent_visitors": 6,
  "minutes": [ { "t": "2026-12-04T18:52:00Z", "visitors": 0, "pageviews": 0 }, "… 30 entries …" ],
  "pages": [ { "value": "/", "visitors": 2, "count": 3 } ],
  "referrers": [ { "value": "", "visitors": 3, "count": 3 } ],
  "countries": [ { "value": "NO", "visitors": 3, "count": 3 } ]
}
```

- `visitors` counts distinct visitors with any event in the last 5 minutes.
- With `detail`: `recent_visitors` counts distinct visitors with any event in the last 30 minutes;
  without `detail` it is `null`. `minutes` has one entry per minute for the last 30 minutes,
  oldest first, the current minute last, in UTC. `pages`, `referrers` and `countries` are the top
  10 for those 30 minutes, as breakdown rows. A row's share is its `visitors` divided by
  `recent_visitors`, as on the overview; on `pages` a visitor counts once on every page they
  saw, so those shares can add up to more than 100%.

### `GET /api/sites/{id}/goals/stats`

Conversions for every goal of the site. Parameters: `from`, `to`, `tz`, `f`, `compare`.

```json
{
  "period": { "from": "2026-11-01", "to": "2026-11-07", "tz": "Europe/Oslo", "interval": "day" },
  "visitors": 1000,
  "previous_visitors": 800,
  "goals": [
    {
      "id": 1, "kind": "event", "value": "newsletter-signup", "created_at": "2026-11-01T10:00:00Z",
      "visitors": 42, "completions": 50, "conversion_rate": 0.042,
      "previous_visitors": 30, "previous_conversion_rate": 0.0375
    }
  ],
  "compare": { "from": "2026-10-25", "to": "2026-10-31", "tz": "Europe/Oslo", "interval": "day" }
}
```

- Top-level `visitors` is every visitor in the period with the same filters, the same number as
  `summary.visitors` from `stats`. It is the denominator of each conversion rate.
- In a goal, `visitors` reached the goal, `completions` counts the matching events or page
  views, and `conversion_rate` is goal visitors divided by top-level visitors (0 when there are
  none).
- `previous_*` describe the comparison period. `compare` appears only with the parameter.
- A site without goals gets `"goals": []` and `0` for both visitor counts.
- Filters select whole visits: with `f=path:is:/pricing`, a goal counts the visitors who reached
  it in a visit that included `/pricing`.

## Breakdown dimensions

These are the values of `dim` in `breakdown` and `export`.

| `dim` | Groups by | `count` is |
|---|---|---|
| `path` | Page path, with the hash route for single-page apps that use one | page views |
| `entry` | First page of each visit | visits |
| `exit` | Last page of each visit | visits |
| `hostname` | Host name of the page, useful when a site has subdomains | page views |
| `referrer` | Host name of the site the visit came from; `""` is direct or unknown | visits |
| `utm_source` | `utm_source` tag of the visit's first page | visits |
| `utm_medium` | `utm_medium` tag of the visit's first page | visits |
| `utm_campaign` | `utm_campaign` tag of the visit's first page | visits |
| `country` | Two-letter country code; `""` is unknown | visits |
| `browser` | Browser name | visits |
| `os` | Operating system | visits |
| `device` | Device type | visits |
| `event` | Custom event name | events |
| `prop_key` | Property keys sent with one custom event (needs `event`) | events |
| `prop` | Values of one property of one custom event (needs `event` and `key`) | events |

## Export

`GET /api/sites/{id}/export` downloads a breakdown or a time series as a CSV file, so you can
work with the numbers in a spreadsheet. It takes the same parameters as `breakdown` and `stats`.

| Parameter | Meaning |
|---|---|
| `what` | Required. `breakdown` or `timeseries` |
| `format` | `csv`, the default and the only format |
| `dim`, `event`, `key` | With `what=breakdown`: as for `breakdown` |
| `limit` | With `what=breakdown`: 1 to 1000, default 1000 |
| `interval` | With `what=timeseries`: as for `stats` |
| common | `from`, `to`, `tz`, `f`, `compare` |

The response is `text/csv; charset=utf-8` with
`Content-Disposition: attachment; filename="<domain>-<dim or timeseries>-<from>-<to>.csv"`, so a
plain link downloads it with the session cookie. The file starts with a UTF-8 byte order mark,
so Excel reads non-English text correctly. When more breakdown rows exist than `limit`, the
response has the header `X-Truncated: true`.

Breakdown columns, in this order:

1. the dimension name, then `visitors`;
2. `pageviews` for `path` and `hostname`, `events` for `event`, `prop_key` and `prop`; none for
   dimensions that count visits, since the next column says the same;
3. `visits`, `bounce_rate`, `avg_duration_seconds`, except for `prop_key` and `prop`;
4. `previous_visitors`, with `compare`.

```text
path,visitors,pageviews,visits,bounce_rate,avg_duration_seconds
/,9,12,11,0.2727,176.2
/blog/privacy-first-analytics,8,10,10,0.4000,145.7
```

Time series columns are `start` (RFC 3339 in `tz`), `pageviews`, `visitors`, `visits`,
`bounce_rate` and `avg_duration_seconds`, and with `compare` the same six again with a
`previous_` prefix. Rates have four decimals and durations one.

A cell that starts with `=`, `+`, `-`, `@`, a tab or a carriage return gets a leading `'`, so a
spreadsheet shows it as text instead of running it as a formula. Paths and event names come from
any browser, so they cannot be trusted. Plain numbers such as `-1` are left alone. Errors are
JSON as elsewhere; a browser that follows a link to one saves no file.

## Goals

A goal is something you want visitors to do: send a custom event, or view a page. Goals are
counted when statistics are read, so a new goal also counts past traffic.

| Method and path | Body | Success | Errors |
|---|---|---|---|
| `GET /api/sites/{id}/goals` | | `200`, an array of goals, oldest first | `404` site |
| `POST /api/sites/{id}/goals` | `{"kind": "path", "value": "/blog/*"}` | `201`, the goal | `400` invalid body or goal, or the site already has 50; `404` site; `409` goal exists |
| `DELETE /api/sites/{id}/goals/{goalId}` | | `204` | `404` site or goal |

```json
{ "id": 3, "kind": "path", "value": "/blog/*", "created_at": "2026-11-12T10:00:00Z" }
```

| `kind` | `value` |
|---|---|
| `event` | A custom event name, matched exactly. Cut to 64 bytes, as stored event names are |
| `path` | A path that starts with `/`. `*` matches any characters, including `/`, so `/blog/*` is every page under `/blog/`. No other character is special. Cut to 1024 bytes |

The value is cleaned the way stored events are (control characters removed, spaces trimmed), so a
value typed as the tracker sends it matches. A site can have at most 50 goals, because each goal
adds work to every conversion query. Creating and deleting goals is logged with the signed-in
user.

## Deleting events

`POST /api/sites/{id}/purge` deletes a site's events in a time window, for example after a burst
of spam. It does the same as [`analytics events purge`](cli.md#events-purge), for hosts where you
have no shell next to the database. The dashboard has it under Settings, Delete events.

```json
{ "from": "2026-11-03T14:00:00Z", "to": "2026-11-03T15:00:00Z", "path": "/wp-login.php" }
```

| Field | Meaning |
|---|---|
| `from` | Required. Start, RFC 3339, inclusive |
| `to` | Required. End, RFC 3339, exclusive. Must be after `from` |
| `path` | Optional. Only events with exactly this path |

The response is `200 {"deleted": 1234}`. A missing or reversed window is `400`, and an unknown
site is `404`. The purge is logged with the signed-in user.

> [!WARNING]
> Deleted events are gone. Check the window in the dashboard first, with the same dates and path
> filter.

## The event endpoint

`POST /api/event` is what the tracking script calls for every page view and custom event. It is
public and accepts requests from any origin. How to add the script to a site is on the
[tracking](../tracking.md) page; what is stored is on the [privacy](../privacy.md) page.

```json
{ "site": "k3f9c7a2bq4x", "type": "pageview", "url": "https://example.com/blog?utm_source=news", "referrer": "https://www.google.com/" }
```

```json
{ "site": "k3f9c7a2bq4x", "type": "event", "name": "signup", "url": "https://example.com/pricing", "props": { "plan": "pro", "seats": 3 } }
```

| Field | Required | Meaning |
|---|---|---|
| `site` | yes | The site id |
| `url` | yes | The page's full `http` or `https` URL. Its host must be the site's domain or a subdomain of it |
| `type` | no | `pageview` (the default) or `event` |
| `name` | for `event` | The custom event name. Cut to 64 bytes |
| `referrer` | no | The URL of the previous page. Only its host name is kept, and only when it is another site |
| `props` | no | Up to 20 properties of a custom event. Keys are cut to 64 bytes. Values must be strings (cut to 256 bytes), numbers or booleans |

The body may be at most 8 KiB, with any content type, because the tracking script sends
`text/plain` to avoid a CORS preflight. Unknown fields are ignored. The request must carry an
`Origin` header whose host is the site's domain or a subdomain; browsers always send one on a
`POST`. `Origin: null` is refused, because any page can produce it from a sandboxed frame.

From the URL the server keeps only the path (plus a hash route such as `#/docs`, without any
query inside it) and the three UTM tags. For the automatic `outbound-link` event it keeps only the
origin and path of the link in the `url` property. Control characters are removed from all
stored text.

| Status | Body (plain text) | Means |
|---|---|---|
| `202` | empty | Accepted. Also the answer, with nothing stored, for bots and for a visitor over its own rate limit, so a script gets no signal |
| `400` | `invalid event` | Unknown site, a URL or `Origin` that does not belong to the site, or a missing `Origin`. Deliberately vague, so a prober learns nothing |
| `400` | `invalid json`, `event name is required`, `unknown event type`, `too many props`, `invalid prop value`, `prop values must be strings, numbers or booleans` | The payload is wrong |
| `413` | `payload too large` | Body over 8 KiB |
| `400` | `unreadable body` | The body could not be read, for example because the client went away |
| `429` | `too many requests` | Over the rate limit for one client address or one upstream address |
| `503` | `server busy` | Over `INGEST_RATE_LIMIT`, the write queue stayed full for 2 seconds, or the database is over `MAX_DATABASE_MB`. Sent with `Retry-After: 5` |
| `500` | `internal error` | The event could not be built or stored |

When Litestream runs next to the server, a `202` for a stored event is sent only after the event
has reached the replica, or after 2 seconds. See
[configuration](configuration.md#litestream-and-the-container).

`OPTIONS /api/event` answers `204` with `Access-Control-Allow-Origin: *`, methods `POST, OPTIONS`,
header `Content-Type`, cached for a day. Every `POST` answer carries the same headers.

## Other public endpoints

### `GET /api/script.js`

The tracking script, built from [`apps/tracker`](../../apps/tracker). It is sent gzipped to
clients that accept it, with an `ETag`, `Access-Control-Allow-Origin: *` and
`Cross-Origin-Resource-Policy: cross-origin`, so any site may load it. It is cached for an hour
(`max-age=3600`, `stale-while-revalidate=86400`), so a new version reaches browsers quickly.

### `GET /healthz`

For uptime checks and container health checks. It asks the database for an answer within
2 seconds.

| Status | Body |
|---|---|
| `200` | `{"status":"ok"}` |
| `503` | `{"status":"unavailable","error":"database unavailable"}` |

### The dashboard

When the binary was built with the dashboard inside (`make build` or the Docker image), any
`GET` or `HEAD` outside `/api` that matches no route serves it: a file from the build if one
exists, such as `/robots.txt` or `/.well-known/security.txt`, otherwise `index.html`, so the
dashboard's own routes work on reload. A missing file under `/assets/` is a `404`
instead, so a stale page fails loudly. Hashed files are cached for a year, everything else is
revalidated. A binary without the dashboard answers these paths with `404`.

`/` is a sign-in page, or the landing page with `LANDING_PAGE=1`. `/login` is always the sign-in
page. Search engines may index only the
landing page: `/` asked for on `PUBLIC_URL`'s host comes
without `X-Robots-Tag`. Every other path, and `/` on any other host such as an IP address,
answers with `X-Robots-Tag: noindex, nofollow`; in demo mode every path does. `robots.txt` keeps
crawlers out of `/api/` only, so they can load the landing page's scripts. Firebase Hosting cannot
tell its hosts apart, so in production `/` is indexable on the `web.app` address too; the
sign-in page carries a `noindex` tag there, and for the landing page the canonical link that `SITE_URL` adds points search engines to the public host.

Every dashboard response carries `Cross-Origin-Opener-Policy: same-origin`, so no other site can
keep a handle on the dashboard's window. The wordmark font is built into `/assets/` with a hash
in its name, so it is cached for a year with the rest; `.webp` images are served as `image/webp`.

## Limits

| Limit | Value | Why |
|---|---|---|
| Events per client IP address (IPv6: per /64 network) | 10 per second, burst 30 | A real visitor sends a few events per page |
| Events per upstream address | 50 per second, burst 200 | Behind a proxy, a ceiling that a forged `X-Forwarded-For` cannot get around |
| Events per visitor and site | 1 per second, burst 60; the excess gets `202` and is dropped | A script replaying one visitor cannot inflate the counts |
| Events from all clients | `INGEST_RATE_LIMIT` per second, burst twice that | Protects the single SQLite writer; see [configuration](configuration.md#limits) |
| Database size | `MAX_DATABASE_MB` | A flood cannot fill the disk |
| Concurrent event writes | 32, then a wait of up to 2 seconds | More would only queue on SQLite's lock |
| Requests under `/api/auth/` per client IP | 5 per second, burst 30 | Sign-in is public and must not be used to hammer GitHub or the session table |
| Requests under `/api/auth/` per upstream address | 20 per second, burst 100 | As for events |
| Event body | 8 KiB | |
| Dashboard request body | 64 KiB | |
| Date range | 1830 days | |
| `interval=hour` / `interval=day` | 7 / 400 days | |
| Filters per request | 10 | |
| Breakdown and export rows | 1000 | |
| Goals per site | 50 | |
| Statistics query time | 10 seconds, then `500` | A slow query must not keep running after the browser gave up |

The client and upstream addresses come from `PROXY_HOPS`; see
[configuration](configuration.md#network-and-proxies). Dashboard endpoints other than sign-in
have no rate limit, since only signed-in users reach them.

## Errors

Dashboard and health endpoints answer errors as JSON with a message meant for people:

```json
{ "error": "site not found" }
```

| Status | Means |
|---|---|
| `400` | A bad parameter or body. The message says which, such as `unknown dim`, `limit must be 1-1000`, `unknown filter dimension "prop"` or `invalid request` for a body that is not valid JSON |
| `401` | `not signed in` |
| `403` | `cross-origin request`, the dev sign-in from another machine, or `demo is read-only` for any change on the public demo |
| `404` | `site not found`, `goal not found`, or `not found` for an unknown path under `/api` |
| `405` | `method not allowed`, with an `Allow` header |
| `409` | The domain or goal already exists |
| `429` | `too many requests`, under `/api/auth/` only (see [limits](#limits)) |
| `500` | `internal error`. The cause is in the server log |

`POST /api/event` is the one exception: it answers in plain text (see
[its status codes](#the-event-endpoint)).

All JSON responses carry `Cache-Control: no-store`. Every API and script response also carries
`X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
`Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`, `X-Frame-Options: DENY`,
`X-Robots-Tag: noindex, nofollow` and, when `PUBLIC_URL` is `https`,
`Strict-Transport-Security: max-age=31536000; includeSubDomains`. The server sets these itself,
so an install without a proxy in front gets them too. The dashboard's files replace the
content security policy and referrer policy with their own, and the landing page drops
`X-Robots-Tag` on the public host (see [the dashboard](#the-dashboard)).
