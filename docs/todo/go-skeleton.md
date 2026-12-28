# go-skeleton

Set up the Go module, the `mikao` command, the dockerized Makefile and
the development stack with PostgreSQL and Redis.

## Why

Every other item builds on it.

## Scope

- `cmd/mikao` with cobra: `version`, and `serve` answering `/healthz`
  and shutting down cleanly.
- `internal/config`, `internal/version`, structured logging.
- Makefile targets build, test, vet, lint, fmt, fmt-check, tidy,
  check-todo and ci; images pinned by digest.
- `compose.yaml`, `.env.example`, `Dockerfile`.
- Left out: schema, frontend, Misskey, production stack.

## Design notes

- Module path `github.com/alviroiskandar/mikao`; chi for routing.
- design.md sections 2 and 10. Ports on 127.0.0.1 only, memory limits,
  no fixed container names, so that several work trees can run their
  stacks side by side.

## Depends on

Nothing.

## Done when

- `make ci` passes on a host with only Docker and make.
- `make up` starts the stack and `/healthz` answers.
