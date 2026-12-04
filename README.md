<div align="center">

# analytics-mlz-no

**Cookie-free web analytics you can host yourself.**<br>
One Go binary, one SQLite file, a 1 KB tracking script and a dashboard worth opening.

[![CI](https://github.com/martinzachariassen/analytics-mlz-no/actions/workflows/ci.yml/badge.svg)](https://github.com/martinzachariassen/analytics-mlz-no/actions/workflows/ci.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/martinzachariassen/analytics-mlz-no/badge)](https://scorecard.dev/viewer/?uri=github.com/martinzachariassen/analytics-mlz-no)
[![Go version](https://img.shields.io/github/go-mod/go-version/martinzachariassen/analytics-mlz-no?filename=apps%2Fserver%2Fgo.mod)](apps/server/go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[How it works](docs/how-it-works.md) · [Privacy](docs/privacy.md) · [Self-hosting](docs/self-hosting.md) · [Tracking a site](docs/tracking.md) · [All docs](docs/README.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/overview-dark.png">
  <source media="(prefers-color-scheme: light)" srcset=".github/assets/overview-light.png">
  <img alt="The dashboard's overview: visitors, visits, page views, bounce rate and visit duration for the last seven days, a chart comparing them with the week before, and the top pages and sources." src=".github/assets/overview-light.png" width="900">
</picture>

</div>

Put one `<script>` tag on your site and see how many people visit, which pages they read, where
they come from and what they click. Nobody gets a cookie, no IP address is stored, and nothing
links a visit today to a visit tomorrow. So there is nothing to put in a cookie banner.

It is built for personal sites, blogs and small teams who want honest numbers without handing
their visitors' data to someone else. It runs [mlz.no](https://mlz.no).

> [!NOTE]
> **Status: pre-1.0.** It works and runs in production, but settings and the database schema can
> still change between minor versions. Read the [changelog](CHANGELOG.md) before you upgrade.

## Why this exists

I wanted to know which pages on my own site people read, without tracking the people. Google
Analytics would have answered, but at the cost of a cookie banner and my visitors' data going to
Google. The privacy-friendly alternatives I could host myself all needed a database server, some
of them two, for what is a modest amount of data.

So this is the smallest thing I could build that answers the question well: one program and one
file. It counts visitors with a hash that changes every day instead of a cookie, keeps a copy of
the database in cloud storage every second so nothing is lost, and gives you a dashboard that is
quick to read.

## How it works

```mermaid
flowchart LR
  V["Visitor's browser<br/>loads your page"] -->|"page view, no cookie"| S["analytics server<br/>one Go binary"]
  S -->|"one row per page view"| D[("SQLite file")]
  D -->|"copied every second"| B["Backup in<br/>cloud storage"]
  Y["You"] -->|"sign in with GitHub"| S
```

1. **Your page loads a small script.** It sends the page's address and where the visitor came
   from. It sets no cookie and stores nothing in the browser.
2. **The server turns it into a visitor count without knowing who it is.** It mixes the visitor's
   IP address and browser with a secret that is replaced every midnight, keeps only the
   resulting number, and throws the address away. The same person counts once a day; after
   midnight, nobody can tell that yesterday's number and today's were the same person.
3. **Everything lands in one SQLite file.** [Litestream](https://litestream.io) copies it to
   cloud storage every second, and the server waits for that copy before it says "got it".
4. **You read it in the dashboard,** signed in with GitHub.

The whole story, with diagrams of every step, is in [how it works](docs/how-it-works.md).

## Quick start

**Try it on your machine** with two years of demo traffic and one-click sign-in. You need
[mise](https://mise.jdx.dev), which installs the pinned Go, Bun and Node for you.

```sh
git clone https://github.com/martinzachariassen/analytics-mlz-no.git
cd analytics-mlz-no
mise install && bun install
make dev
```

Open <http://localhost:5173>. `make dev` also starts a demo site on <http://localhost:8081> that
sends real events, and prints what runs where.

**Host it** on a server with Docker:

```sh
cp deploy/docker/.env.example deploy/docker/.env   # then fill it in
docker compose -f deploy/docker/docker-compose.yml up -d --build
```

Then add your site in the dashboard and put the script on every page:

```html
<script defer src="https://analytics.example.com/api/script.js" data-site="YOUR_SITE_ID"></script>
```

[Self-hosting](docs/self-hosting.md) walks through the settings, GitHub sign-in, HTTPS and
backups. [Google Cloud](deploy/gcp/README.md) is the reference setup behind mlz.no, with
Terraform.

## What you get

<table>
  <tr>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset=".github/assets/realtime-dark.png">
        <source media="(prefers-color-scheme: light)" srcset=".github/assets/realtime-light.png">
        <img alt="The realtime view: three visitors now, page views per minute for the last 30 minutes, and the pages, referrers and countries they came from." src=".github/assets/realtime-light.png">
      </picture>
    </td>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset=".github/assets/detail-dark.png">
        <source media="(prefers-color-scheme: light)" srcset=".github/assets/detail-light.png">
        <img alt="The detail panel for one page: its visitors, visits, bounce rate and visit duration, a chart over time, and its referrers and countries, with buttons to filter the dashboard or make the page a goal." src=".github/assets/detail-light.png">
      </picture>
    </td>
  </tr>
</table>

- **The numbers that matter:** visitors, visits, page views, bounce rate and visit duration, with
  a comparison to the period before.
- **Breakdowns** by page, entry and exit page, referrer, UTM campaign, country, browser, OS and
  device. Click any row to see it on its own or filter the whole dashboard by it.
- **Realtime,** custom events, outbound links, and goals with conversion rates.
- **Single-page apps** work out of the box, hash routers included.
- **CSV export** of the tables and the main chart, keyboard shortcuts, and light and dark themes.

## Privacy at a glance

| Stored for each page view | Never stored |
|---|---|
| Time, page path and host | IP address |
| The referring site's name (`news.ycombinator.com`) | User agent |
| UTM campaign tags | Query strings and the rest of the referrer |
| Country, from a local file | City or region |
| Browser, OS and device type, without versions | Cookies or anything in the browser |
| A visitor number that is only valid for one day | Anything that links one day to the next |

Bots are answered but not counted. [Privacy](docs/privacy.md) lists every field, where it comes
from and why, and what to tell your visitors.

## Built with

| Part | Choice | Why |
|---|---|---|
| Server | Go, standard library routing | One small binary with nothing to update or audit beyond the standard library |
| Database | SQLite ([`modernc.org/sqlite`](https://gitlab.com/cznic/sqlite), pure Go) | One file, no database server, no credentials; the binary builds anywhere without a C compiler |
| Backup | [Litestream](https://litestream.io) | Copies the database to object storage every second, so a lost server does not lose data |
| Tracking script | TypeScript, no dependencies | About 1 KB gzipped, so it costs your visitors almost nothing; CI fails above 1100 bytes |
| Dashboard | React, Vite, Tailwind, [shadcn/ui](https://ui.shadcn.com), Recharts | Fast to build and pleasant to read; served by the same binary, so there is one origin |
| Sign-in | GitHub OAuth | No passwords to store, reset or leak |
| Countries | [DB-IP Lite](https://db-ip.com), a local file | No IP address ever leaves the server |
| Tooling | mise, Bun, Biome, golangci-lint, Playwright with axe | Pinned tools, one command (`make verify`) that runs exactly what CI runs |

The trade-offs behind these choices, and what they cost, are under
[design choices](docs/how-it-works.md#design-choices).

## Documentation

| I want to... | Read |
|---|---|
| Understand how it counts visitors without cookies | [How it works](docs/how-it-works.md) |
| Know what is stored, and what to tell visitors | [Privacy](docs/privacy.md) |
| Add the script to my site, count events and goals | [Tracking a site](docs/tracking.md) |
| Run it on my own server | [Self-hosting](docs/self-hosting.md) |
| Run it on Google Cloud | [Google Cloud reference deployment](deploy/gcp/README.md) |
| Look up a setting, an endpoint or a command | [Configuration](docs/reference/configuration.md) · [API](docs/reference/api.md) · [CLI](docs/reference/cli.md) |
| Change the code | [Development](docs/development.md) |

## What it does not do

Some things are left out on purpose, mostly because they would break the privacy promise:

- **No cookies, fingerprinting or following a person across days.**
- **No city or region,** only the country.
- **No full URLs or query strings,** which often carry tokens and personal data.
- **No multi-tenant hosting.** Everyone you let in sees every site. Run one instance per team.
- **No scaling out.** SQLite and Litestream want one writer; grow by giving the one machine more.

The reasons are in [out of scope](docs/how-it-works.md#out-of-scope-and-why).

## Contributing

Issues and pull requests are welcome. [Contributing](.github/CONTRIBUTING.md) explains how to set
up, what the checks are and what a good pull request looks like, and everyone is expected to
follow the [code of conduct](.github/CODE_OF_CONDUCT.md). Report security problems privately, as
described in the [security policy](.github/SECURITY.md).

## License

[MIT](LICENSE). IP geolocation by [DB-IP](https://db-ip.com), under CC BY 4.0.
