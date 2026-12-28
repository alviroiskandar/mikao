# 10. Development

- The host needs Docker, make and git. Go, Node, sqlc and the linters run in
  pinned images.
- The Go module is called `mikao`, without a hosting address, so the
  sources build from any clone, wherever it is hosted.
- `master` holds releases, `dev` the work in progress. Each item is
  built on its own branch and merged into `dev`.

## Development stack

`compose.yaml` runs mikao, the renderer, PostgreSQL, Redis and, on
request, Misskey. Ports are published on 127.0.0.1 only and containers
have memory limits, since the stack may share a host with others.

Two Misskey instances run locally, because connecting to several servers
is central to mikao: the current release and the oldest one supported. A
script creates their accounts and access tokens. They do not federate
with each other, so remote users and notes are not covered until that is
added.

## Tests

- Unit tests need no services. The Misskey client's use recorded or
  hand-written answers.
- Integration tests use a real PostgreSQL and Redis, one database per
  test. `make test` starts both for the run, with their data in memory,
  and removes them when it ends. They share the test container's network
  namespace, which has only a loopback interface, so runs cannot disturb
  each other and tests cannot reach the internet. `internal/dbtest`
  migrates one database per run and copies it for each test.
- Misskey tests run against the local instances and confirm what the
  design assumes about its API.
- Browser tests cover rendering with and without the renderer, and two
  accounts in two tabs.
