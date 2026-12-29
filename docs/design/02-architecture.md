# 2. Architecture

## Processes

    browser --> mikao serve (Go) --> Misskey servers
                  |   |   |
                  |   |   +--> renderer (Node, internal)
                  |   +------> Redis
    mikao CLI ----+----------> PostgreSQL

- `mikao serve` is the only public entry point. It serves pages, the
  JSON API, static files and WebSockets, holds the connections to
  Misskey and runs the scheduler.
- The renderer turns a page's data into HTML with React. It listens on
  an internal network only and has no access to PostgreSQL, Redis,
  Misskey or any key.
- The `mikao` command is the same binary. It uses the service layer
  directly, not the HTTP API, so it works while the web server is down.

TLS is ended by a reverse proxy in front of `mikao serve`
([section 11](11-deployment.md)).

## Packages

    cmd/mikao           commands: flags, output, nothing else
    internal/config     environment variables
    internal/service    every operation, with its permission checks
    internal/api        the data as JSON, for programs
    internal/authz      roles and what they may do
    internal/password   hashing passwords
    internal/totp       codes of authenticator apps
    internal/db         queries (sqlc), transactions, migrating
    internal/dbtest     a database of its own for each test
    internal/mastodon   client for the Mastodon API
    internal/misskey    client for the Misskey API and streaming
    internal/breaker    not asking a service that is down
    internal/cache      answers of Misskey, per connection or per server
    internal/richtext   HTML of strangers as a small tree
    internal/redisconn  the client for Redis
    internal/redistest  the Redis of the tests, and ways for it to fail
    internal/netguard   outgoing connections to user-supplied hosts
    internal/secret     encryption of stored keys and secrets
    internal/web        HTTP handlers, sessions, rendering
    migrations          schema (goose)
    web                 React application and renderer (TypeScript)

`internal/web` and `cmd/mikao` are thin: each parses its input, calls
one operation in `internal/service` and presents the result. Neither
touches the database or Misskey itself.

Every operation takes an actor: a logged-in user or the command line. The
scheduler acts as the owner of each post. The service decides from the actor what is allowed, and
the audit log records it. Automation will be one more kind of actor.

An operation checks its input and does what takes long, such as hashing
a password, before it begins its transaction. In the transaction it
reads who acts and in which role, decides, writes, and adds the audit
entry, so a change and its entry exist together or not at all. An actor
who is a user carries only an id: the role and whether the user is
disabled always come from the database, never from the session.

Operations that change users run one at a time, under a lock on the
table that readers do not notice. They are rare, and it spares each of
them from reasoning about the others. An operation that changes something
else reads its acting user `FOR SHARE` instead, so that the user is not
disabled or demoted before it ends. One that changes a connection locks
the actor first, then the owner, then the connection; in another order,
two operations could block each other.

An operation that can end a session or the use of a connection calls
`endsAccess`. Once it is committed, open streams of that user look again
whether they may go on (sections 5 and 8).

No transaction is open while Misskey is asked. The operation checks
beforehand whether it is allowed, and decides again afterwards, with what
is true then. An answer about a key says nothing if the key has been
replaced since: each connection counts its keys.

Changes of settings run one at a time as well, under a lock on their
table.

`internal/web` limits how often passwords and codes are tried, since only there
strangers can. Finding the user of a session and removing expired ones
have no actor: the first finds out who that is, and nobody can see the
second.

## A page request

1. Go refuses requests from other sites, authenticates the session and
   resolves the account in the URL.
2. It loads the page's data through the service layer. The result, a
   view, holds the page's name and data.
3. It sends the view to the renderer, which returns the HTML, the title
   and the description.
4. It answers with the HTML and the view embedded as JSON, which React
   uses to take over the page. Later navigation fetches the next page's
   view from `/api/v1/pages/<path>`.

Go decides everything about the answer but its text: status, headers,
canonical URL and which page a URL shows. React has no table of routes.

If the renderer fails or exceeds its time limit, Go sends the same
document without the rendered HTML and the browser renders it. An
outage of the renderer therefore costs speed, not function. While it is
down, only one request every few seconds tries it, so that the others
don't wait for the time limit. An error for a single page doesn't count
as an outage.

A page that never finishes rendering would block the renderer's only
thread for good. A second thread notices when the first has done nothing
for about ten seconds and ends the process, which Docker then starts
again ([decision](decisions/2026-12-28-renderer-watchdog.md)).
