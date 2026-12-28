# misskey-forks

Support further forks of Misskey.

## Why

mikao works with Misskey and Sharkey. Many people use servers that run
another fork, above all misskey.io.

## Scope

- The variant that misskey.io runs, then yojo-art. The
  [decision](../design/decisions/2026-12-29-supported-forks.md) says why
  these, and why not others.
- An instance of each in `deploy/misskey/forks.yaml`, with the tests of
  `make test-forks` and `make test-forks-web`.
- Say in the README and the design which releases are supported.
- Optional for Sharkey: longer content warnings, poll choices and
  descriptions of files, custom emoji whose names have letters beyond
  ASCII, and a clear message if a text is too long because of its emoji,
  which Sharkey counts twice.

## Design notes

- Compare with a running Misskey what each endpoint answers, also where
  nothing fails. The dangerous differences are the silent ones.
- What a server can do should be found out from the server, not from its
  name or version, wherever that is possible.
- What mikao promises must hold on every supported server: nothing is
  posted twice, or shown to more people than the author chose.
- [Decision](../design/decisions/2026-12-29-optional-revocation.md) on
  servers where keys cannot be revoked, and on the oldest release.

## Depends on

Nothing.

## Done when

- `make test-forks` and `make test-forks-web` pass against each supported
  fork.
