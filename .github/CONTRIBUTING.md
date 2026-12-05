# Contributing

Thank you for helping. This page says what kind of change fits the project and what a pull
request needs before it can be merged. The details of the development setup are in
[development](../docs/development.md).

## What fits

The project aims to stay small: cookie-free, one binary, one SQLite file, easy to host yourself.
Bug fixes, documentation, accessibility, performance and privacy improvements are always
welcome. Some features are left out on purpose, such as anything that needs a cookie or stores
more about a visitor; [how it works](../docs/how-it-works.md#out-of-scope-and-why) lists them under "Out of scope",
with the reasons.

Before a larger change, open an issue first, so we can agree on the approach before you spend
time on it.

## Setup

```sh
mise install && bun install   # pinned tools and packages, plus the pre-commit hook
make dev                      # API, dashboard and a demo site with seeded data
make verify                   # CI's code checks, locally
```

Everything else, from the demo data to the release process, is in
[development](../docs/development.md).

## What a pull request needs

- `make verify` passes. It runs the same script as CI.
- The title is a [Conventional Commit](https://www.conventionalcommits.org/), such as
  `fix(ingest): ...` or `feat(web): ...`. Pull requests are squash-merged, so the title becomes
  the commit on `main`.
- The [pull request template](PULL_REQUEST_TEMPLATE.md) is filled in.
- The code follows the rules in [CLAUDE.md](../CLAUDE.md): the invariants, readable code and
  comments.
- Tests cover any change in behaviour.

## A change lands with its doc

Update the page that describes what you changed, in the same pull request.

| If you change | Update |
|---|---|
| An environment variable | [configuration](../docs/reference/configuration.md) |
| An API endpoint, parameter or response | [API](../docs/reference/api.md) |
| A CLI command or flag | [CLI](../docs/reference/cli.md) |
| What is stored or logged | [privacy](../docs/privacy.md) |
| The tracking script's options or behaviour | [tracking](../docs/tracking.md) |
| How counting, limits or sign-in work | [how it works](../docs/how-it-works.md) |
| The Docker image, Compose file or backups | [self-hosting](../docs/self-hosting.md) |
| Terraform, the deploy workflow or alerts | [GCP deployment](../deploy/gcp/README.md) |
| The checks, tooling or demo data | [development](../docs/development.md) |
| Anything a user would notice | A line under "Unreleased" in [CHANGELOG.md](../CHANGELOG.md) |

Go tests fail when an environment variable or an API dimension is missing from the reference
pages, and the `Docs links` check fails on a broken link or anchor.

## Security problems

Do not open a public issue. Follow [SECURITY.md](SECURITY.md).

## Code of conduct

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).
