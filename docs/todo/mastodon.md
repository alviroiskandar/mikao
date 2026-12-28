# mastodon

Support accounts on Mastodon servers.

## Why

Many people have accounts on both, and want them side by side.

## Scope

- Find out how much of mikao can be offered with Mastodon's API, and what
  has to change inside mikao for a second kind of server.
- Connect accounts, read timelines, threads, profiles and notifications,
  post, reply, boost, favourite, vote and follow, now or at a later time,
  with live updates, in the web interface and on the command line.
- Servers of other software with the same API, where it costs nothing.

## Design notes

- Mastodon's API has little in common with Misskey's: OAuth with an
  application registered at each server, posts as HTML, favourites in
  place of reactions, other visibilities, polls and notifications.
- What mikao promises must hold here too: nothing is posted twice, or
  shown to more people than the author chose.
- HTML from servers is untrusted.
- Pages of Misskey accounts stay as they are.

## Depends on

- [`misskey-forks`](misskey-forks.md)

## Done when

- Tests against a real Mastodon server cover each part, as those of `make
  test-misskey` do for Misskey.
