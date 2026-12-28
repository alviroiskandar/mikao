# Design

What mikao does, how it is built and why. Each section is a file under
[design/](design/). A change that alters the design updates the
sections it touches in the same series of commits.

1. [Overview](design/01-overview.md): purpose, first version, later work
2. [Architecture](design/02-architecture.md): processes, packages, requests
3. [Identity](design/03-identity.md): users, roles, logins, audit log
4. [Misskey accounts](design/04-misskey-accounts.md): connecting them, keys, server addresses
5. [Misskey access](design/05-misskey-access.md): API calls, limits, caching, streaming
6. [Web interface](design/06-web.md): URLs, server-side rendering, untrusted content
7. [Scheduled posts](design/07-scheduler.md): sending once, at the right time
8. [Data](design/08-data.md): what PostgreSQL and Redis hold
9. [Command line](design/09-cli.md): the `mikao` tool
10. [Development](design/10-development.md): toolchain, tests, local Misskey
11. [Deployment](design/11-deployment.md): the production stack, secrets, upgrades, backups

Decisions between alternatives are recorded one per file under
[design/decisions/](design/decisions/), named by date and subject, with
what was rejected and why.

Statements about Misskey's behaviour were read from the source of
release 2026.12.1. They are confirmed by integration tests against that
release and the oldest supported one as the features that rely on them
are built. Most tests also run against the supported forks. Where it
matters, the design says "some servers" of what they do differently.
