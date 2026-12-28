# 2026-12-29: Sharkey is supported, other forks not yet

mikao works with Sharkey from 2025.4.7 on. All its tests of real servers
pass with that release and with 2025.4.8, which `make test-forks` runs.
Of the forks that go by a name of their own, it is the one that most servers
use. It gets security fixes, and its API is that of Misskey 2025.4.1 with additions.

Next, in this order (`docs/todo/misskey-forks.md`):

- The variant that misskey.io runs. More people use that one server than
  any other of Misskey. By its source, it has every endpoint that mikao
  needs, and keys cannot revoke themselves.
- yojo-art, which is based on Misskey 2026.10.0 and is maintained.

Not planned, as of this date:

- CherryPick: its last release that is no beta is of November 2025, and
  little has happened since January 2026.
- Iceshrimp (JS): it lacks `emojis` and `i/notifications-grouped`, its API
  has gone its own way since 2023, and it gets only fixes.
- Iceshrimp.NET: it is a new program without Misskey's API.
- Firefish: servers run releases of 2024, and no newer one was found.

These are not refused by name. If a server has all endpoints, one can
connect an account and see how far it goes. Iceshrimp (JS) is refused for
lack of two. None of them was run; this was read in their sources and on
their pages.

Rejected: supporting all forks of a certain age at once. Each changes other
things, and what went wrong with Sharkey showed only on a running server:
wrong answers rather than errors.
