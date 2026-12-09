# Tracking a site

This page shows how to add the tracking script to a website, what it sends, how to count custom
events and goals, and how to check that it works. It is for anyone who edits a site's HTML. The
last sections are for developers: single-page apps, the JavaScript API and Content-Security-Policy.

On this page:

- [Add the script](#add-the-script)
- [Script attributes](#script-attributes)
- [What the script sends](#what-the-script-sends)
- [Single-page apps](#single-page-apps)
- [Outbound links](#outbound-links)
- [Custom events](#custom-events)
- [Goals](#goals)
- [Exclude yourself](#exclude-yourself)
- [Content-Security-Policy](#content-security-policy)
- [Check that it works](#check-that-it-works)

## Add the script

1. Add the site in the dashboard (**Add site**) or with `analytics sites add -domain example.com`.
   You get a site id, a 12-character code such as `k3m9x2p7q4ab`.
2. Put this tag in the `<head>` of every page. Use your analytics server's address and your site
   id. The dashboard's **Site settings** page shows the tag with both filled in.

```html
<script defer src="https://analytics.example.com/api/script.js" data-site="k3m9x2p7q4ab"></script>
```

`defer` lets the page render first. The script is about 1.1 KB gzipped and sets no cookies.

The server accepts events only from the site's domain and its subdomains: a site for `example.com`
also counts `blog.example.com`. A `www.` prefix is ignored. Add any other domain as its own site.

## Script attributes

The script reads these attributes from its own tag
([`index.ts`](../apps/tracker/src/index.ts)).

| Attribute | Default | What it does |
|---|---|---|
| `data-site` | (required) | The site id. Without it the script does nothing |
| `data-api` | `/api/event` on the script's host | Where to send events, if not the host that served the script |
| `data-auto="false"` | on | Turn off automatic page views; send them with `mlz.pageview()` |
| `data-hash="true"` | off | Count the `#` part of the URL as part of the page, for hash routers |
| `data-allow-localhost="true"` | off | Also track on `localhost`, `*.localhost`, `127.x.x.x`, `0.0.0.0`, `[::1]` and `file:` pages |
| `data-respect-dnt="true"` | off | Send nothing when the browser's Do Not Track setting is on. Off by default because nothing personal is sent anyway |

Loading the script twice on one page is harmless: the second copy sees `window.mlz` and stops.

## What the script sends

Each page view or event is one small JSON `POST` to `/api/event`. The script uses `fetch`
with `keepalive`, which survives the page closing and works whatever `Referrer-Policy` your site
has. The body goes as plain text, so the browser sends no CORS preflight.

```json
{"site":"k3m9x2p7q4ab","type":"pageview","url":"https://example.com/pricing?utm_source=newsletter","referrer":"https://news.ycombinator.com"}
```

- **`url`**: the page address without its query string, except `utm_*` tags, and without the `#`
  part unless `data-hash="true"`. Query strings often carry tokens and search terms.
- **`referrer`**: only the scheme and host of the previous page, and only on the first page view
  after the page loads. It says how the visitor arrived, not where they clicked inside the site.
- **`name`** and **`props`**: for custom events only.

The server answers `202 Accepted` with no body. It turns the request into the fields listed in
[privacy](privacy.md); [how it works](how-it-works.md) follows one request from start to end.

## Single-page apps

With automatic page views on, the script counts a page view when:

- the page loads,
- the app calls `history.pushState` or `history.replaceState` (the script wraps both),
- the visitor goes back or forward (`popstate`),
- the browser restores the page from its back-forward cache,
- a prerendered page is actually shown. Pages prerendered but never opened are not counted.

The same page twice in a row counts once. The script compares addresses without their query
string, so a `replaceState` that only changes query parameters is not a new page view: a search box,
a filter, or a site that removes `utm_*` tags from the address bar after the visitor arrived. The
first page view still carries the `utm_*` tags.

**Hash routers** (`example.com/#/docs`): add `data-hash="true"`. The script then also listens for
`hashchange`. The server keeps the fragment only when it looks like a route, starting with `#/` or
`#!`, and drops any query inside it: `/#/reset?token=abc` is stored as `/#/reset`. Plain anchors
such as `#pricing` are dropped ([`pagePath`](../apps/server/internal/ingest/event.go)).

**Manual page views**: set `data-auto="false"` and call `mlz.pageview()` yourself. Pass a URL or
path to count a different page than the current one:

```js
window.mlz?.pageview("/checkout/done");
```

## Outbound links

A click or middle-click on a link to another host sends an event named `outbound-link` with one
property, `url`: the link's origin and path only (`https://github.com/mlz`). The query string and
fragment are dropped by the script and again by the server, because they can carry tokens. A link
to another subdomain of your own site counts as outbound too.

## Custom events

**From HTML**, add `data-mlz-event` to any element. A click on the element, or on anything inside
it, sends the event. Each `data-mlz-event-*` attribute becomes a property, its name in camelCase:

```html
<button data-mlz-event="signup" data-mlz-event-plan="pro" data-mlz-event-billing-cycle="yearly">
  Sign up
</button>
```

This sends `signup` with `{ "plan": "pro", "billingCycle": "yearly" }`. An element with
`data-mlz-event` is not also counted as an outbound link.

**From JavaScript**, call `window.mlz.track(name, props)`:

```js
window.mlz?.track("signup", { plan: "pro", seats: 3, trial: true });
```

Use `?.`: `window.mlz` exists only after the deferred script has run, and never when an ad
blocker stops it. Calls made before that are lost; there is no queue.

The server enforces these limits ([`ingest/event.go`](../apps/server/internal/ingest/event.go)):

| What | Limit | Past the limit |
|---|---|---|
| Event name | 64 bytes, leading and trailing spaces removed | Cut; an empty name is refused (`400`) |
| Properties per event | 20 | Refused (`400`) |
| Property key | 64 bytes | Cut |
| Property value | 256 bytes; a string, number or boolean | Cut; objects, arrays and `null` are refused (`400`) |
| Whole request | 8 KB | Refused (`413`) |

Numbers and booleans are stored as text. Never put personal data, such as an email address, in a
name or property; see [privacy](privacy.md#what-is-stored-for-each-event).

## Goals

A goal is something you want visitors to do. The overview shows, for each goal, how many visitors
reached it and the conversion rate: their share of all visitors. Add goals under **Site settings,
Goals**, or with **Make this a goal** in a page's or event's detail view. A site can have up to 50.

| Kind | Value | Matches |
|---|---|---|
| Event | `signup` | Custom events with exactly this name |
| Page | `/thanks` | Page views of exactly this path |
| Page | `/blog/*` | Page views whose path matches; `*` matches any characters, `/` included |

Matching is case-sensitive. A page goal must start with `/`; for a hash route, include it:
`/#/docs`. Goals are computed from stored events when you look, so a new goal also counts past
traffic ([`store/goals.go`](../apps/server/internal/store/goals.go)).

## Exclude yourself

The script sends nothing when any of these is true
([`core.ts`](../apps/tracker/src/core.ts)):

| Case | How |
|---|---|
| Your own browser | Run `localStorage.setItem("mlz_ignore", "true")` in the console on your site, then reload. Remove the key to be counted again |
| Local development | Automatic on `localhost` and similar hosts, unless `data-allow-localhost="true"` |
| Automated browsers | Automatic when `navigator.webdriver` is set (Playwright, Selenium) |
| Global Privacy Control | Always, when the browser sends it (`navigator.globalPrivacyControl`). A site cannot turn it off |
| Do Not Track | With `data-respect-dnt="true"` |

To leave out a page, leave the script tag off that page. There is no per-page setting.

## Content-Security-Policy

If your site sends a Content-Security-Policy header, allow the analytics origin for the script and
for the request it makes. Use the `data-api` origin in `connect-src` if you set one.

```text
script-src 'self' https://analytics.example.com;
connect-src 'self' https://analytics.example.com;
```

The server sends the script with `Access-Control-Allow-Origin: *` and
`Cross-Origin-Resource-Policy: cross-origin`, so a site with strict cross-origin rules can still
load it. Browsers cache it for an hour, so a new version reaches visitors within about an hour
([`script.go`](../apps/server/internal/script/script.go)).

## Check that it works

1. Open your site in a private window without extensions.
2. Open the browser's developer tools, **Network** tab, and reload.
3. Look for `script.js` (status `200` or `304`) and `event` (status `202`).
4. Open the dashboard's **Realtime** view: you should appear under **Visitors now** within about
   ten seconds, the view's refresh interval.

| Symptom | Likely cause |
|---|---|
| No `script.js` request | The tag is missing, or an ad blocker removed it. A short, neutral hostname for the analytics server is blocked less often than one containing "analytics" |
| `script.js` loads, no `event` request | You are excluded: `localhost`, `mlz_ignore`, Global Privacy Control, Do Not Track with `data-respect-dnt`, or an automated browser |
| `event` answers `400 invalid event` | The page's domain does not match the site's domain, or `data-site` is wrong |
| `event` blocked in the console | The site's Content-Security-Policy; see above |
| `202` but nothing in the dashboard | The server treated the request as a bot (for example a headless browser), or one visitor sent more than the rate limit allows. Both are answered `202` on purpose |
| `429` or `503` | Rate limits or a full database; see [how it works](how-it-works.md#bots-and-abuse) |
