# CLAUDE.md

Cookie-free, self-hostable web analytics: one Go binary, one SQLite file, a 1.1 KB tracking
script and a React dashboard. It runs mlz.no, and it is public so anyone can read it, host it or
fork it.

This file is the rulebook. The reasoning lives in the README and `docs/`; link to it rather than
repeat it here.

## Map

| Path | Holds | Explained in |
|---|---|---|
| `apps/server/cmd/analytics` | the binary: `serve`, `sites`, `events`, `sessions`, `db`, `seed`, `version` | [CLI](docs/reference/cli.md) |
| `apps/server/internal/` | one package per job: `ingest`, `store`, `api`, `auth`, `config`, `server`, ... | [how it works](docs/how-it-works.md#the-go-packages) |
| `apps/server/internal/store/migrations` | numbered SQL migrations, embedded | [data model](docs/how-it-works.md#the-data-model) |
| `apps/tracker` | the tracking script, built into `apps/server/internal/script/script.js` | [tracker](docs/development.md#working-on-the-tracker) |
| `apps/web` | the dashboard: React, Vite, Tailwind, shadcn/ui | [dashboard](docs/development.md#working-on-the-dashboard) |
| `deploy/docker` | image, compose file, Litestream config, backup and restore tests | [self-hosting](docs/self-hosting.md) |
| `deploy/gcp/terraform` | the Google Cloud setup behind mlz.no | [deploy/gcp](deploy/gcp/README.md) |
| `scripts/` | `dev.sh`, `demo.sh`, `verify.sh`, `release-notes.sh`, `github-settings.sh`, `check-replica.sh` | [development](docs/development.md) |

## Commands

```sh
mise install && bun install   # first time: pinned tools, JS packages, pre-commit hook
make dev                      # API :8080, dashboard :5173, demo site :8081, seeded data
make verify                   # the quality gate: CI's code checks, locally
make test                     # Go, tracker and dashboard tests
make lint / make format       # Biome, gofmt, golangci-lint
make tracker                  # rebuild script.js after changing apps/tracker/src
cd apps/web && bun run e2e    # Playwright + axe against a seeded server
```

## Invariants

- **Never store an IP address or a raw user agent.** Only coarse, derived fields. A stored field
  that changes also changes [privacy](docs/privacy.md).
- **A visitor is a hash with a daily salt.** Only today's salt is stored; yesterday's is deleted at midnight, so
  hashes from different days cannot be linked.
- **No user input in SQL.** Breakdown dimensions are a whitelist in `store.Dimensions`.
- **Migrations are append-only.** Add a new numbered file; never edit one that has run.
- **The session cookie is `__session`.** Firebase Hosting forwards no other cookie.
- **Dashboard routes go through `API.Register` or the auth mux,** never the root mux, so they get
  the cross-origin (CSRF) check. Mutating endpoints read their body with `httpx.ReadJSON`.
- **Rate limits key on parsed IP addresses** (`httpx.ClientIP`, `PeerIP`), never on header text.
  Check the peer limiter before the client limiter.
- **An event is answered only after Litestream has replicated it** (`internal/replica`).
- **The tracker stays under 1100 B gzipped,** and the committed `script.js` matches its source.
  CI checks both.
- **Pure Go, no CGO.** SQLite is `modernc.org/sqlite`; routing is the standard `net/http`.
- **`apps/web/src/components/ui` is generated** by shadcn. Restyle it from `index.css`, never by
  hand.

## Readable code

Code is read far more often than it is written. Write it for someone reading it top to bottom for
the first time.

- **More lines beat clever lines.** If a shorter version needs a second look, write the longer one.
- **Return early.** Handle the error and leave; keep the success path at the left margin.
- **One assignment per line.** `v, err := f()` is fine; `a, b, c := x, y, z` is not.
- **Names say what a thing is.** Single letters only in loops of a few lines.
- **Numbers get names.** `maxBodyBytes`, not `8 << 10`.
- **A function does one thing.** Past about 60 lines, split it into named steps.
- **No cleverness for its own sake:** no closures called on the spot, no generics for one type,
  no map literals of pointers to loop over.
- Match the code around you.

## Comments

The default is no comment. A comment says **why**, and only when the code cannot: a security
reason, a concurrency subtlety, a workaround for someone else's bug. Never restate the line below,
never write an essay above a package, never leave commented-out code. A better name beats a
comment.

## A change lands with its doc

A change to behaviour, configuration, an endpoint, a CLI command or a stored field updates its
page in the same PR, and gets a line in `CHANGELOG.md` if a user would notice. Go tests fail if an
environment variable or an API dimension is missing from the reference pages.

## Git and PRs

- Conventional Commits, for commits and PR titles. Fill in the PR template.
- Merging to `main`, tagging and releasing happen only when Martin asks. `main` takes squash
  merges only.
- CI job `name:`s are required checks in `scripts/github-settings.sh`. Renaming one means
  changing it there too.

## Deploy

Every merge to `main` deploys itself once CI passes (`.github/workflows/deploy.yml`). `make deploy`
is the manual fallback; never run it while a deploy is in progress. Terraform `plan` and `apply`
are run by hand by Martin, never by CI.
