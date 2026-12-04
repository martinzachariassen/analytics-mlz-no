<div align="center">

# analytics-mlz-no

**Cookie-free web analytics you can host yourself.**<br>
One Go binary, one SQLite file, a 1.1 KB tracking script and a dashboard worth opening.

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
file. It counts visitors with a hash that changes every day instead of a cookie, can keep a copy
of the database in cloud storage every second so nothing is lost, and gives you a dashboard that is
quick to read.

## How it works

```mermaid
flowchart LR
  V["Visitor's browser<br/>loads your page"] -->|"page view, no cookie"| S["analytics server<br/>one Go binary"]
  S -->|"one row per page view"| D[("SQLite file")]
  D -->|"copied every second<br/>(when you set a bucket)"| B["Backup in<br/>cloud storage"]
  Y["You"] -->|"sign in with GitHub"| S
```

1. **Your page loads a small script.** It sends the page's address and where the visitor came
   from. It sets no cookie and stores nothing in the browser.
2. **The server turns it into a visitor count without knowing who it is.** It mixes the visitor's
   IP address and browser with a secret that is replaced every midnight (UTC), keeps only the
   resulting number, and throws the address away. The same person counts once a day; after
   midnight, nobody can tell that yesterday's number and today's were the same person.
3. **Everything lands in one SQLite file.** Point [Litestream](https://litestream.io) at a
   bucket and it copies the file to cloud storage every second; the server then waits for that
   copy before it says "got it".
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

Signing in to the dashboard needs a GitHub OAuth app and HTTPS in front;
[self-hosting](docs/self-hosting.md) sets up both. Until then, the server already counts: add
your site from the command line, which prints its id,

```sh
docker compose -f deploy/docker/docker-compose.yml exec analytics analytics sites add -domain example.com
```

and put the script on every page:

```html
<script defer src="https://analytics.example.com/api/script.js" data-site="YOUR_SITE_ID"></script>
```

[Self-hosting](docs/self-hosting.md) walks through the settings, GitHub sign-in, HTTPS and
backups, including the bucket for the every-second copy. [Google Cloud](deploy/gcp/README.md) is the reference setup behind mlz.no, with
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
- **Single-page apps** work out of the box; hash routers with `data-hash="true"`.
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

## Why it is built this way

Every choice below favours one thing: a system one person can run, understand and trust. Each has
a cost, and the cost is written down too.

### One program instead of a stack

Self-hosted analytics usually means an application server plus a database server, sometimes two,
each to install, upgrade, secure and back up. Here the server, the dashboard and the tracking
script are one binary, and the database is one file next to it.

```mermaid
flowchart TB
  subgraph usual["A usual self-hosted stack"]
    direction LR
    A1["App server"] --> P1[("Database server")]
    A1 --> P2[("Second database<br/>for events")]
  end
  subgraph here["This project"]
    direction LR
    A2["analytics<br/>(server + dashboard + script)"] --> F[("analytics.db<br/>one SQLite file")]
    F -.->|"Litestream, every second"| R["Copy in cloud storage"]
  end
```

**Why:** a few sites' traffic is a modest write load, and one file needs no database server, no
network hop and no passwords. **The cost:** one machine and one writer. It grows by giving that
machine more, not by adding machines.

### Counting people without a cookie

To count a visitor once, the server must recognise the same person on their second page view.
Instead of handing them a cookie, it makes a number from their IP address, browser and a secret
salt, and keeps only the number. The salt is replaced every midnight (UTC) and the old one deleted.

```mermaid
flowchart LR
  P["Same person,<br/>same browser"] --> D1["Monday<br/>salt A"]
  P --> D2["Tuesday<br/>salt B"]
  D1 --> H1["visitor 4821…"]
  D2 --> H2["visitor 9173…"]
  D1 -.->|"salt A deleted at midnight"| X["gone for good"]
```

**Why:** nothing is stored on the visitor's device, and once the salt is gone nobody, including
whoever runs the server, can link Monday's number to Tuesday's. **The cost:** someone who comes
back tomorrow counts as a new visitor tomorrow, so a week's visitors are more than a week's
people.

### An answer means it is saved

With a bucket configured, the server says "got it" (`202`) only after Litestream has copied the
event to cloud storage. On
Cloud Run an instance can be stopped at any moment, and an event that only reached its disk would
be lost with it.

```mermaid
sequenceDiagram
  participant B as Visitor's browser
  participant S as analytics server
  participant D as SQLite file
  participant L as Litestream
  participant R as Cloud storage
  B->>S: page view
  S->>D: write one row
  S->>L: sync now
  L->>R: upload the change
  L-->>S: done
  S-->>B: 202 Accepted
```

**Why:** an accepted event survives a crash. **The cost:** an answer waits for an upload. Events
that arrive together share one upload, and after two seconds the server answers anyway and lets
Litestream catch up.

### The other choices

| Choice | Instead of | Why | The cost |
|---|---|---|---|
| Raw events, computed when you look | Pre-summed tables | Any filter combination works, and a new goal also counts the past | Queries slow down as events pile up |
| One write connection, four readers | A pool of writers | A slow dashboard query never blocks an incoming event | Writes queue, so there is a limit on waiting writes |
| Bots get a silent `202` (an empty "OK") | An error | A bot cannot tell that it was spotted, so it cannot tune itself | A misconfigured client gets no error either; the logs say why |
| The dashboard inside the binary | A separate web server | `docker compose up` gives a working system on one origin, with no CORS | A dashboard change means a new server build |
| GitHub sign-in only | Passwords | No passwords to store, reset or leak | You need a GitHub account |
| Go's standard library for routing and CSRF | A web framework | Nothing extra to update or audit | Some plumbing is written by hand |

The long version of each is under [design choices](docs/how-it-works.md#design-choices).

## Built with

| Part | Choice | Why |
|---|---|---|
| Server | Go, standard library routing | One small binary with five direct dependencies, so there is little to update or audit |
| Database | SQLite ([`modernc.org/sqlite`](https://gitlab.com/cznic/sqlite), pure Go) | One file, no database server, no credentials; the binary builds anywhere without a C compiler |
| Backup | [Litestream](https://litestream.io) | Copies the database to object storage every second, so a lost server does not lose data |
| Tracking script | TypeScript, no dependencies | About 1.1 KB gzipped, so it costs your visitors almost nothing; CI fails above 1100 bytes |
| Dashboard | React, Vite, Tailwind, [shadcn/ui](https://ui.shadcn.com), Recharts | Fast to build and pleasant to read; served by the same binary, so there is one origin |
| Sign-in | GitHub OAuth | No passwords to store, reset or leak |
| Countries | [DB-IP Lite](https://db-ip.com), a local file | No IP address ever leaves the server |
| Tooling | mise, Bun, Biome, golangci-lint, Playwright with axe | Pinned tools, one command (`make verify`) that runs CI's code checks locally |

## How it got here

The first version, from server to dashboard and cloud setup, was built in one day. The month that
followed went into making it trustworthy rather than bigger.

```mermaid
timeline
  title From first commit to public release
  3 Nov 2026 : First version in a day : server, tracking script, GitHub sign-in, dashboard, Terraform
  4 Nov : Bots, spam and floods kept out : alerts and an operations dashboard
  12 Nov : Rounds of review and hardening : CSRF protection, separate read and write connections, fuzz tests, accessibility tests : goals and CSV export
  13–22 Nov : Dashboard redesign and colour system : dashboard built into the binary : a tracking pixel added
  4 Dec : Events replicated before they are answered : backups copied off-site : the tracking pixel removed again
  December : Rewritten to be read : code that reads top to bottom : docs written again from the code
```

Each round of review found something real and fixed it, and each left a new rule, page or check
behind. After a month the docs had grown to 28 pages around the code instead of out of it, and the
code had been tightened to pass reviews rather than to be read. So before going public, the
project changed its rule from "prove everything" to "explain it simply": the code was rewritten
to read top to bottom, and the docs were thrown away and written again from what the code does.
The tests, checks and security stayed; the noise went. The full record is in the
[changelog](CHANGELOG.md).

Some features did not survive. A tracking pixel for emails and READMEs was built and removed,
because an image request carries no `Origin` to check against the site and image proxies hide
what makes the numbers useful. Public share links were dropped before they were built, because
they would add a way in without a sign-in for no one who needed it.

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
