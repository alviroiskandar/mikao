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
- New notes enter an open list through `withNewer` in
  `web/src/notes/list.ts`, which refuses them unless they follow its
  newest one. After a gap in the stream, ask for `since` first. A list
  that has lost its newest notes takes none until they are loaded again.
- Changes of notes, such as reactions and deletions, go to
  `useReportNote`, which applies them wherever the page has the note.
- Inserting notes above needs `useStill`, so that what one reads stays
  where it is. Pages that are kept for going back get no new notes.
- A stream gets its client from `useConnection`.

## Depends on

- `notifications`
- `note-actions`

## Done when

- Test with two tabs shows one upstream socket.
- Test of a dropped upstream connection.
