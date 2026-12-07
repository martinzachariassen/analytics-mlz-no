# Security policy

This page says how to report a security problem in mlz analytics and what happens next. It is for
anyone who finds one, whether you run the software or only read the code.

## Report a vulnerability

Report it privately through GitHub: **Security → Report a vulnerability** on the repository
(<https://github.com/martinzachariassen/analytics-mlz-no/security/advisories/new>). Do not open a
public issue or pull request, because that tells everyone before there is a fix.

Include what you found, how to reproduce it, and the version or commit you tested.

You get an acknowledgement within a few days. This is a personal project maintained in spare
time, so there is no fixed time to a fix, but confirmed issues in scope come first. You are
credited in the release notes unless you prefer not to be.

## Supported versions

The latest release gets fixes. Older versions do not, so upgrade to get one; within 1.x an upgrade
keeps what [versioning](../docs/versioning.md) lists as stable.

## In scope

- Sign-in and sessions: GitHub OAuth, the `__session` cookie, the cross-origin (CSRF) check.
- Reading or changing statistics or sites without being signed in and on the allowlist.
- The event endpoint: injection, denial of service with small requests, getting around the
  site's hostname check or the rate limits.
- Anything that stores or leaks an IP address or a raw user agent.
- SQL injection, cross-site scripting in the dashboard, and the served tracking script.

How the server defends against each of these is described in
[how it works](../docs/how-it-works.md).

## Out of scope

- Findings that need an already compromised server, database or GitHub account.
- Network floods beyond the built-in limits; those are the hosting platform's job.
- Missing hardening headers on platforms you configure yourself (Firebase Hosting, Cloud Run).
- Event spam that stays within the rate limits. Event collection is public by design, as with
  any analytics tool: a script can send whatever a browser sends. Remove spam with
  `analytics events purge` ([CLI](../docs/reference/cli.md#events-purge)).
- Advisories in packages used only by development and deploy tools (`firebase-tools`, the
  shadcn CLI). `bun audit --prod` in CI covers what ships in the dashboard.
