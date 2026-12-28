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

## Depends on

- `notifications`
- `note-actions`

## Done when

- Test with two tabs shows one upstream socket.
- Test of a dropped upstream connection.
