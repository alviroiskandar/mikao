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

TLS is ended by a reverse proxy in front of `mikao serve`.

## Packages

    cmd/mikao           commands: flags, output, nothing else
    internal/config     environment variables
    internal/service    every operation, with its permission checks
    internal/authz      roles and what they may do
    internal/db         queries (sqlc), transactions, migrating
    internal/dbtest     a database of its own for each test
    internal/misskey    client for the Misskey API and streaming
    internal/netguard   outgoing connections to user-supplied hosts
    internal/secret     encryption of stored keys
    internal/web        HTTP handlers, sessions, rendering
    migrations          schema (goose)
    web                 React application and renderer (TypeScript)

`internal/web` and `cmd/mikao` are thin: each parses its input, calls
one operation in `internal/service` and presents the result. Neither
touches the database or Misskey itself.

Every operation takes an actor: a logged-in user, the command line, or
the scheduler. The service decides from the actor what is allowed, and
the audit log records it. Automation will be one more kind of actor.

## A page request

1. Go authenticates the session and resolves the account in the URL.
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
