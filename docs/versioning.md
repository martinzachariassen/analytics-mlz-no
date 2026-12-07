# Versioning

This page says what you can rely on when you upgrade, and what may change. It is for anyone who
runs the server, puts the script on a site or builds on either.

Releases follow [Semantic Versioning](https://semver.org/). Within 1.x, an upgrade does not break
anything listed as stable below; a change that would, waits for 2.0. The
[changelog](../CHANGELOG.md) lists what each version changes.

## Stable

| What | Where it is described |
|---|---|
| Environment variables: names, meaning and accepted values | [Configuration](reference/configuration.md) |
| The `analytics` commands, their flags and exit codes | [CLI](reference/cli.md) |
| `POST /api/event` and `GET /api/script.js` | [API](reference/api.md#the-event-endpoint) |
| The script's `data-*` attributes and `window.mlz` | [Tracking a site](tracking.md) |

Your data is stable too: any 1.x version opens a database from an earlier 1.x version and brings it
up to date when it starts.

## Internal

These can change in any version:

- The dashboard's own API: everything under `/api` except the two endpoints above.
- The database schema. Read the data through the dashboard or its CSV export.
- Log messages and what the commands print.
- The Go packages, the Docker image's contents and the Terraform setup.

A new version may also recognise more browsers, bots or countries, so the numbers it counts can
shift a little.

## Going back

There is no downgrade. A version refuses to start on a database that a newer one has changed, so
going back means [restoring a backup](self-hosting.md#backups-and-restore) from before the upgrade
and starting the older version. Events since that backup are lost.
