# live-updates

Stream new notes, note changes and notifications to open pages and to
`--follow`.

## Why

The Misskey client updates live.

## Scope

- One upstream socket per watched connection, fan-out, reconnection,
  catching up.

## Design notes

- design.md section 5. Disabling a connection or ending a session closes
  its streams: an open one calls `Authenticate` again from time to time,
  which also counts as use of the session.
- Upgrades from other origins are refused for all routes already.
- `internal/service/connection_state.go` names the operations after which
  the running server must be told that a connection or its key has ended,
  also when the command line ran them. Design section 8 says how.
- A stream gets its client from `useConnection`.

## Depends on

- `notifications`
- `note-actions`

## Done when

- Test with two tabs shows one upstream socket.
- Test of a dropped upstream connection.
