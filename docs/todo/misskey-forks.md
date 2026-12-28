# misskey-forks

Support yojo-art, a fork of Misskey.

## Why

mikao works with Misskey, Sharkey and the variant of misskey.io. yojo-art
is maintained and close to Misskey, but it treats who can see a note
differently. Whoever connects an account there today can post a note "only
on this server" that goes to other servers.

## Scope

- Offer no note that stays on its server where there is none, and post none.
  The endpoint `endpoint`, asked for `notes/create`, tells whether it takes
  `localOnly`.
- Replies in a channel follow the visibility of the note and need not be
  public there. The composer must not say that they stay on the server.
- A note has a setting for searching (`searchableBy`). Offer it, or decide
  what mikao sends.
- An instance in `deploy/misskey/forks.yaml`, with the tests of `make
  test-forks` and `make test-forks-web`.
- Optional for Sharkey: longer content warnings, poll choices and
  descriptions of files, custom emoji whose names have letters beyond
  ASCII, and a clear message if a text is too long because of its emoji,
  which Sharkey counts twice.

## Design notes

- [Decision](../design/decisions/2026-12-29-supported-forks.md) on the
  forks.
- Compare with a running Misskey what each endpoint answers, also where
  nothing fails. The dangerous differences are the silent ones.
- What a server can do should be found out from the server, not from its
  name or version, wherever that is possible.
- What mikao promises must hold on every supported server: nothing is
  posted twice, or shown to more people than the author chose.

## Depends on

Nothing.

## Done when

- `make test-forks` and `make test-forks-web` pass against each supported
  fork.
