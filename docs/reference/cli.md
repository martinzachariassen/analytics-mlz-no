# CLI reference

The server is one program, `analytics`. This page lists everything it can do from a command
line: start the server, add a site, delete spam, sign people out, check a database file and
fill a development database with demo data.

It is for whoever runs the server and has a shell next to its database file. The code is in
[`apps/server/cmd/analytics`](../../apps/server/cmd/analytics).

On this page:

- [Overview](#overview)
- [How to run it](#how-to-run-it)
- [Running next to the server](#running-next-to-the-server)
- [`serve`](#serve)
- [`sites add`](#sites-add)
- [`sites list`](#sites-list)
- [`events purge`](#events-purge)
- [`sessions revoke`](#sessions-revoke)
- [`db check`](#db-check)
- [`db strip-salts`](#db-strip-salts)
- [`seed`](#seed)
- [`lease acquire`](#lease-acquire)
- [`version`](#version)
- [Help, errors and exit codes](#help-errors-and-exit-codes)

## Overview

| Command | What it does |
|---|---|
| `analytics` or `analytics serve` | Runs the web server |
| `analytics sites add -domain DOMAIN [-name NAME]` | Adds a site and prints its id |
| `analytics sites list` | Lists all sites |
| `analytics events purge -site ID -from TIME -to TIME [-path PATH]` | Deletes a site's events in a time window |
| `analytics sessions revoke [-user LOGIN]` | Signs one dashboard user, or everyone, out everywhere |
| `analytics db check [-path FILE]` | Checks that a database file is sound, without changing it |
| `analytics db strip-salts -path FILE` | Removes the visitor salts from a copy of the database |
| `analytics seed [-days N] [-scale X] [-reset] [-public] [-live [-demo ADDR]]` | Fills a development or public demo database with demo sites |
| `analytics lease acquire [-- COMMAND...]` | Waits for the replica lease, then runs a command while holding it (the Docker image's start script) |
| `analytics version` | Prints the version |

Every command except `version` reads the same environment variables as the server (see
[configuration](configuration.md)) and stops if one of them is invalid. For the admin commands
the one that matters is `DATABASE_PATH`, the database file, which defaults to
`data/analytics.db` in the current folder. `sites`, `events` and `sessions` only open a database
that exists: run from the wrong folder they stop with `error: no database at <full path>: set
DATABASE_PATH to the server's database file` instead of creating an empty one and reporting
success. Only `serve` and `seed` create the file.

## How to run it

| Where | How |
|---|---|
| From a clone of the repository | `go run ./apps/server/cmd/analytics <command>`, from the repository root |
| A built binary | `analytics <command>` |
| Docker Compose | `docker compose -f deploy/docker/docker-compose.yml exec analytics analytics <command>` |

In the Docker image, the start script runs Litestream and the server only for `serve` or no
command. Any other command runs `analytics` directly, against `/data/analytics.db`.

## Running next to the server

All commands open the same SQLite file as the server, so they must run on the machine (or in the
container) that holds it. They can run while the server is running:

- The database is in WAL mode, so readers never block the writer and the writer never blocks
  readers.
- A command that writes waits up to 5 seconds for the server to finish its own write, then
  fails with a "database is locked" error. `events purge` deletes in batches of 5000 rows, so it
  never holds the lock for long and incoming events keep arriving.
- Changes go into the same file, so Litestream copies them to the replica like any other.

Two cautions:

- Opening the database applies any migrations the binary has and the database lacks. Run the
  same version as the server, or a newer command changes the schema under an older server.
  `db check` and `db strip-salts` are the exceptions: they apply no migrations, and `db check`
  never writes.
- On a host without a shell next to the database, such as Cloud Run, use the dashboard or the
  [API](api.md) instead: **Settings** adds sites and
  [`POST /api/sites/{id}/purge`](api.md#deleting-events) deletes spam.

## `serve`

```sh
analytics serve
```

Runs the web server. It is also what `analytics` does with no command. It opens the database
(creating it and its folder if needed) and applies migrations, opens the country database, and
listens on `ADDR` or `PORT`. In the background it runs maintenance at startup, every hour and just
after midnight UTC: it replaces the daily visitor salt, deletes expired dashboard sessions and,
with `RETENTION_DAYS` set, deletes old events.

On `SIGINT` (<kbd>Ctrl+C</kbd>) or `SIGTERM` it stops taking new requests and gives running
ones 4 seconds to finish. Cloud Run allows 10 seconds after `SIGTERM`, and the rest is left for
Litestream's last upload and, with `REPLICA_LEASE=1`, for releasing the replica lease. A second
signal stops it at once.

With `REPLICA_LEASE=1` it first takes over the lease that `lease acquire` took, before it opens
(and migrates) the database, and renews it while it runs. It stops by itself, the same way, when
an instance of a newer revision asks for the lease. It exits with an error, without releasing
it, if another instance has taken the lease. `serve` takes no flags: settings
come from the environment, and `analytics serve -h` or any other argument is an error.

It logs JSON lines. These startup lines tell you what is turned on:

| Message | Means |
|---|---|
| `listening` | Started. Shows `version`, `addr`, `db`, `log_level` and the settings in use |
| `github sign-in enabled` | Sign-in is on. Shows the allowed users and the callback URL to register with GitHub |
| `GITHUB_CLIENT_ID not set; dashboard sign-in is disabled` | Tracking works, but nobody can open the dashboard |
| `GEOIP_DB_PATH not set; country will not be recorded` | No country database. The Docker image ships one, so you see this only when running the binary yourself |
| `dashboard not built into this binary; …` | This binary serves the API only. Build with `make build` or use the Docker image to get the dashboard too |
| `DEV_LOGIN=1: everyone who opens the dashboard is signed in as "dev"; …` | Development mode. Never in production |
| `replica lease taken` | `REPLICA_LEASE=1`: this instance holds the lease and may restore and write |
| `replica lease: waiting for another instance to release it` | Another instance holds the lease. Logged every 10 seconds while it waits |
| `replica lease: a newer revision asked for it; stopping to hand it over` | A deploy: this instance stops, replicates its last writes and releases the lease |
| `replica lease released` | The next instance may take over |
| `replica lease: requests still running at shutdown may write after the last sync; …` | Requests outlived the 4 seconds `serve` gives them. The lease expires by itself, so the next instance starts about 35 seconds later |
| `replica lease: another instance took it before it was released` | This instance had lost the lease already, usually because it got no CPU while idle |

## `sites add`

Adds a site to track and prints the id that goes in the script tag (see
[tracking](../tracking.md#add-the-script)).

```sh
analytics sites add -domain example.com -name "My blog"
```

```text
Created site "My blog" (example.com)
Site ID: k3f9c7a2bq4x
```

| Flag | Required | Meaning |
|---|---|---|
| `-domain` | yes | The domain to track. Events from its subdomains count too |
| `-name` | no | A display name. Defaults to the domain |

The domain is cleaned as in the API: the scheme, path, port and a leading `www.` are removed and
international names are stored in punycode. It must contain a dot (`localhost` and names ending in
`.localhost` excepted), and each domain can be added once. The rules are listed under
[sites](api.md#sites) in the API reference. The id is 12 random letters and digits.

| Error | Cause |
|---|---|
| `error: domain is required` | No `-domain` |
| `error: domain must be a hostname such as example.com` | Not a valid host name, or no dot |
| `error: a site with this domain already exists` | Added before |

## `sites list`

```sh
analytics sites list
```

```text
ID            NAME     DOMAIN       CREATED
k3f9c7a2bq4x  My blog  example.com  2026-12-04
```

Renaming and deleting sites is done in the dashboard (**Settings**) or through the
[API](api.md#sites).

## `events purge`

Deletes one site's events in a time window, for example after a burst of spam.

```sh
# Everything on 3 November 2026 (UTC)
analytics events purge -site k3f9c7a2bq4x -from 2026-11-03 -to 2026-11-04

# One path, in a one-hour window
analytics events purge -site k3f9c7a2bq4x -from 2026-11-03T14:00:00Z -to 2026-11-03T15:00:00Z -path /wp-login.php
```

```text
Deleted 1234 events.
```

| Flag | Required | Meaning |
|---|---|---|
| `-site` | yes | The site id |
| `-from` | yes | Start, **inclusive**: `YYYY-MM-DD` (midnight UTC) or an RFC 3339 time |
| `-to` | yes | End, **exclusive**, in the same formats. Must be after `-from` |
| `-path` | no | Only events with exactly this path |

| Error | Cause |
|---|---|
| `error: -from: parsing time …` | A date or time in neither format |
| `error: -site is required and -from must be before -to` | Missing site, or a window that is empty or reversed |
| `error: site "…": not found` | No site with this id |

> [!WARNING]
> There is no undo except restoring a backup. Check the window in the dashboard first, with the
> same dates and a filter on the path.

## `sessions revoke`

Signs dashboard users out everywhere by deleting their sessions.

```sh
analytics sessions revoke -user octocat   # one user
analytics sessions revoke                 # everyone
```

```text
Revoked 3 sessions.
```

| Flag | Required | Meaning |
|---|---|---|
| `-user` | no | The GitHub username whose sessions to delete. Without it, every session is deleted |

You rarely need it: removing a user from `ALLOWED_GITHUB_USERS` already signs them out at their
next request. Use it when a laptop is lost or a session cookie may have leaked.

## `db check`

Checks that a file is a sound analytics database: SQLite's `quick_check` finds no damage, and
the schema has been created. It never creates the file, applies no migrations and writes
nothing, so it is safe on the live database, a backup or a restored copy.

```sh
analytics db check                      # the file in DATABASE_PATH
analytics db check -path restored.db    # any other file
```

```text
restored.db: ok
```

| Flag | Required | Meaning |
|---|---|---|
| `-path` | no | The file to check. Defaults to `DATABASE_PATH` |

When the check fails it prints `error: <file>: <problem>` and exits with `1`. The problem is what
SQLite reports, `not an analytics database`, or that the file does not exist. The backup job
([`deploy/docker/backup.sh`](../../deploy/docker/backup.sh)) runs it on every restored copy before
upload, so a damaged database fails the job instead of becoming a backup. Run it on a backup file
before you restore from it.

## `db strip-salts`

Deletes the visitor salts from a database file and rebuilds the file with `VACUUM`, so no copy of
a salt is left in it. Run it on a copy, never on the database a server is using: it applies no
migrations and does not coordinate with a running server.

```sh
analytics db strip-salts -path backup.db
```

```text
backup.db: salts removed
```

| Flag | Required | Meaning |
|---|---|---|
| `-path` | yes | The copy to strip. It has no default, so a bare `analytics db strip-salts` cannot strip the live database in `DATABASE_PATH`: it stops with `error: db strip-salts: -path is required; run it on a copy, never on the live database` |

The backup job ([`deploy/docker/backup.sh`](../../deploy/docker/backup.sh)) runs it on every
restored copy before upload. Backups are kept for months, and with a day's salt anyone holding the
backup could recompute that day's visitor ids
([privacy](../privacy.md#the-daily-salt)). The cost: a server restored from a backup creates a new
salt, so visitors already counted that day are counted again.

## `seed`

Fills a database with demo sites and synthetic traffic, so the dashboard has something to
show while you work on it. `make dev` runs it for you. Which demo site shows which dashboard
feature is described on the [development](../development.md#the-demo-data) page.

```sh
DEV_LOGIN=1 analytics seed                          # create the demo sites if they are missing
DEV_LOGIN=1 analytics seed -days 90 -scale 0.2      # less history, less traffic
DEV_LOGIN=1 analytics seed -reset                   # delete the demo sites and create them again
analytics seed -public                              # the public demo's file: two sites, a year back and a year ahead
```

```text
Seeded Fjord Labs Blog (demo) (c8k866tvfm5b, localhost) with 168 events over 3 days in 0.0s.
Created Side Project (demo) (rynfnk4ya9cu, side.localhost) without events, to show a site waiting for its first one.
```

| Flag | Default | Meaning |
|---|---|---|
| `-days` | `730`, or `365` with `-public` | Days of history |
| `-scale` | `1` | Multiplies the amount of traffic |
| `-reset` | off | Deletes the demo sites and their events first, then creates them again. Refused unless `DEV_LOGIN=1`, which the server only allows on localhost, so it cannot wipe a production database by accident |
| `-live` | off | After seeding, keeps adding visits as they happen until you press <kbd>Ctrl+C</kbd>, so the **Realtime** view has visitors. Refused with `-public` |
| `-public` | off | Needs a new (or empty) file in `DATABASE_PATH`, and does not need `DEV_LOGIN`. Seeds the [public demo](configuration.md#landing-page-and-public-demo)'s sites instead: Fjord Labs Blog (`fjordlabs.example`) and Nordlys Coffee (`nordlyscoffee.example`), a shop with a cart, a checkout and goals. Their site ids are fixed, `fjordwriting` and `coffeeroasts`, so links into the demo keep working after a re-seed. It also seeds a year of traffic ahead, which no query counts before its time, and then freezes the file (no write-ahead log, no free pages) so `DEMO=1` can open it immutable. Seed a fresh file with each release: the server refuses a file whose migrations do not match its own |
| `-demo` | none | With `-live`, also serves a demo page on this address, such as `127.0.0.1:8081`, that loads the real tracking script and sends events to the first demo site. Refused without `-live` or with `-public` |

The demo sites are found by domain (`localhost`, `docs.localhost`, `old.localhost`,
`side.localhost`, `landing.localhost`, `demo.localhost`). A demo site that already exists keeps its data unless you pass `-reset`, and
the command says so. Other sites in the database are never touched. Use it only on a development
database: `make dev` uses `data/dev.db`.

Two guards keep it away from a real database. Without `-public` it is refused unless
`DEV_LOGIN=1`, which the server only allows on localhost without GitHub sign-in:
`error: seed adds made-up traffic and is only allowed with DEV_LOGIN=1; seed -public writes a new
file instead`. With `-public` it refuses a `DATABASE_PATH` that already exists and is not empty,
because it would add its sites to that file and then rewrite it: `error: seed -public writes a new
file, and <file> already exists; delete it or set DATABASE_PATH to a new file`.

## `lease acquire`

```sh
analytics lease acquire -- litestream restore -if-db-not-exists -o /data/analytics.db gs://bucket/analytics
```

Used by the Docker image's start script with `REPLICA_LEASE=1`; you do not run it yourself. It
waits until it holds the replica lease, asking an instance of an older Cloud Run revision to hand
it over, then runs the command after `--` while it renews the lease. When the command succeeds
the lease stays held, for the `analytics serve` that starts next with the same
`REPLICA_LEASE_OWNER`. When the command fails, the lease is released and the command's error is
returned. Without a command it only waits for the lease. It needs `REPLICA_LEASE=1`,
`REPLICA_LEASE_OWNER` and a `gs://` `LITESTREAM_REPLICA_URL`; see
[configuration](configuration.md#litestream-and-the-container).

## `version`

```sh
analytics version      # also -version and --version
```

```text
analytics v1.0.0
```

A release prints its tag, such as `v1.0.0`. A local build prints `dev-` and the first seven characters of the
commit, or `dev` without one. It reads no settings, so it works with any environment.

## Help, errors and exit codes

There is no `help` command. `-h` after a command that takes flags (`sites add`, `events purge`,
`sessions revoke`, `db check`, `db strip-salts`, `seed`) prints its flags with their descriptions and defaults. A
command with a missing subcommand prints its usage line, such as
`error: usage: analytics sites add|list`; an unknown one prints an error naming it, such as
`error: unknown sites command "x"`. An argument that belongs to no flag stops the command before it
does anything, so `analytics sessions revoke octocat`, with `-user` forgotten, signs nobody out:
`error: sessions revoke: unexpected argument "octocat"`.

| Exit code | When |
|---|---|
| `0` | Success, or `-h` |
| `1` | An error, printed to standard error as `error: <message>`, including an invalid setting or an unknown command |
| `2` | An unknown flag; the command's flags are printed too |
