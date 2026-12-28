# 2026-12-29: Sharkey, misskey.io and yojo-art are supported

- **Sharkey** from 2025.4.7 on. All tests of real servers pass with that
  release and with 2025.4.8, which `make test-forks` runs. Of the forks that
  go by a name of their own, it is the one that most servers use. It gets
  security fixes, and its API is that of Misskey 2025.4.1 with additions.
- **The variant that misskey.io runs**, tested with 2026.7.0-io.4a. More
  people use that server than any other of Misskey. It changes several times
  a month and has no releases for others to rely on, so mikao promises
  nothing for older ones. The tests run against a local instance with the
  default settings, and never against misskey.io itself.

- **yojo-art** from 1.12.0 on, which the tests run. It is a fork of
  CherryPick, based on Misskey 2026.10.0, and is maintained. It treats who
  sees a note differently:
  - It has no notes that stay on their server, so mikao offers and sends none
    there ([decision](2026-12-29-notes-that-stay.md)).
  - Notes in its channels can go to other servers, and a reply to one is not
    in the channel. mikao offers for it what it offers for any reply.
  - A note says who finds it by searching. mikao follows the setting of the
    account ([decision](2026-12-29-searchability.md)).

  mikao does not show what only yojo-art has: the title and the time of an
  event that a note announces, and when a note is going to be deleted by
  itself.

mikao keeps to the limits of Misskey where a fork allows more, such as the
longer content warnings of Sharkey. Nobody has missed that yet.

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
