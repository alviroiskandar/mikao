# mastodon

Live updates with accounts on Mastodon servers.

## Why

Pages of these accounts do not change by themselves, and only the numbers of
unread notifications are asked for, once a minute. With accounts on Misskey
servers, new notes and notifications appear as they come.

## Scope

- New, edited and deleted posts of the timelines, and new notifications, on open
  pages and with `--follow` on the command line.
- `OpenStream` of `mastodonServer` in `internal/service`, and `Live` in the
  `Abilities` of these accounts.
- The words that say that nothing appears by itself: `README.md`, `docs/cli`,
  `docs/api/stream.md`, sections 1, 4, 5 and 9 of the design, the page of the
  connections, and `mikao account add`.

No further scope is needed, so nobody has to approve mikao again
([section 4](../design/04-misskey-accounts.md#mastodon-servers)).

Not planned: editing posts, bookmarks, lists, editing filters, Mastodon's own
scheduled posts, and other software with the same API. GoToSocial, for one,
ignores both the key that keeps a post from being made twice and the list of whom
it may go to.

## Design notes

What follows was read in the source of Mastodon or tried with real servers:

- A stream tells of new, edited and deleted posts of the timelines one has
  asked for, but not of favourites, boosts or votes, and confirms nothing. It
  can be on another host than the pages.
- A stream tells of new notifications, but not of their number or that they were
  read elsewhere. `useNewest` then adds them by their ids, which get longer.
- An account may use 300 calls in 5 minutes for each token, and 300 that page
  through lists in 15 minutes with all its programs together.
- What `StreamConnected` and `StreamRefused` are to mean here is in
  [section 5](../design/05-misskey-access.md#what-a-server-can-do).

## Depends on

Nothing.

## Done when

- Tests against real Mastodon servers show that a post and a notification
  appear, and that what came during a break is not missed.
