# 2026-12-29: Sharkey and misskey.io are supported, other forks not yet

- **Sharkey** from 2025.4.7 on. All tests of real servers pass with that
  release and with 2025.4.8, which `make test-forks` runs. Of the forks that
  go by a name of their own, it is the one that most servers use. It gets
  security fixes, and its API is that of Misskey 2025.4.1 with additions.
- **The variant that misskey.io runs**, tested with 2026.7.0-io.4a. More
  people use that server than any other of Misskey. It changes several times
  a month and has no releases for others to rely on, so mikao promises
  nothing for older ones. The tests run against a local instance with the
  default settings, and never against misskey.io itself.

Next would be **yojo-art**, which is based on Misskey 2026.10.0 and is
maintained. A trial with 1.12.0 passed most tests. It is not supported, as it
needs a decision about who sees a note
(`docs/todo/misskey-forks.md`):

- It has no notes that stay on their server. It ignores the wish for one,
  and sends the note to other servers.
- Its channels are not only for its own server either, and replies in them
  need not be public.
- A note has a setting for searching, `searchableBy`. mikao does not send it,
  and would have to offer it or decide on a value.

Not planned, as of this date:

- CherryPick: its last release that is no beta is of November 2025, and
  little has happened since January 2026.
- Iceshrimp (JS): it lacks `emojis` and `i/notifications-grouped`, its API
  has gone its own way since 2023, and it gets only fixes.
- Iceshrimp.NET: it is a new program without Misskey's API.
- Firefish: servers run releases of 2024, and no newer one was found.

These are not refused by name. If a server has all endpoints, one can
connect an account and see how far it goes. Iceshrimp (JS) is refused for
lack of two. None of these four was run; this was read in their sources and
on their pages.

Rejected: supporting all forks of a certain age at once. Each changes other
things, and what goes wrong shows only on a running server: wrong answers
rather than errors.
