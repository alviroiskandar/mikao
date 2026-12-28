# database-base

Add migrations with goose, typed queries with sqlc on pgx, and a test
helper giving each test its own database.

## Why

Identity and connections need a schema, and tests need isolation to run
in parallel.

## Scope

- `mikao migrate` and the schema check when `serve` starts.
- `make generate` and `check-generated`.
- `internal/dbtest`; `make test` starts and removes a PostgreSQL and
  Redis of its own.

## Design notes

- design.md section 8. UUIDv7 ids are made in Go.

## Depends on

- `go-skeleton`

## Done when

- A test creates, migrates and drops its database.
- `serve` refuses an outdated schema.
