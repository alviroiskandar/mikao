# misskey-forks

Support Sharkey and other forks of Misskey.

## Why

Many servers run a fork. Some of these are based on releases of Misskey
that are older than the oldest one mikao supports.

## Scope

- Find out which forks have the API that mikao uses, by running them and
  the tests of `make test-misskey` against them.
- Support Sharkey, and those others that people use, are maintained, and
  need little code of their own.
- Say in the documentation which servers are supported, and to the user
  when theirs is not.

## Design notes

- What a server can do should be found out from the server, not from its
  name or version, wherever that is possible.
- What mikao promises must hold on every supported server: nothing is
  posted twice, or shown to more people than the author chose.
- [Decision](../design/decisions/2026-12-29-optional-revocation.md) on the
  oldest release.

## Depends on

Nothing.

## Done when

- `make test-misskey` passes against each supported fork.
