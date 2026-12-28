# mastodon

Support accounts on Mastodon servers.

## Why

Many people have accounts on both, and want them side by side.

## Scope

Each step is merged on its own. Accounts can be connected already, but only by
tests ([section 4](../design/04-misskey-accounts.md)). `internal/mastodon` has
the calls for the first step, tested with the instances of `make
mastodon-up`. `remoteServer` in `internal/service` is the interface that they
have to meet; [section 5](../design/05-misskey-access.md) says how.

1. Reading: timelines, threads, profiles, content as HTML, media, polls,
   emoji and the filters of the account. From here on users can connect:
   what `WithMastodon` in `internal/service` allows is then normal.
2. Notifications, following and follow requests.
3. Writing: posts, replies, direct posts, boosts, favourites, votes, deleting,
   files and quotes, now or at a later time.
4. Live updates.

Each step that needs more scopes adds them to `mastodonScopes` and
`mastodonPermissions`. mikao then registers another application, and
connections from before show what they lack, once they are checked, until they
are approved again.

Not planned: editing posts, bookmarks, lists, editing filters, Mastodon's own
scheduled posts.

## Decisions

- [Mastodon answers in mikao's own types
  ](../design/decisions/2026-12-29-mastodon-structure.md)
- [4.7.0 is the oldest supported release
  ](../design/decisions/2026-12-29-oldest-mastodon.md)
- [One application for each owner and server
  ](../design/decisions/2026-12-29-mastodon-applications.md), and no pasted
  tokens
- Other software with the same API is refused. GoToSocial, for one, ignores
  both the key that keeps a post from being made twice and the list of whom it
  may go to.

## Design notes

What mikao promises must hold here too: nothing is posted twice, or shown to
more people than the author chose. Pages of Misskey accounts stay as they
are. What follows was tried with Mastodon 4.5 and 5.0, or read in their
source:

- `Idempotency-Key` holds for an hour, but is stored only after the post was.
  So the table `submissions` stays what counts, and mikao does not ask again
  by itself if the outcome is unknown.
- Mastodon accepts a public reply to a private or direct post. `audienceFor`
  must stay in front of it.
- A direct post goes to whom its text names, and to nobody else. With
  `allowed_mentions`, Mastodon refuses it if that is somebody more. This does
  not seem to be documented, so a test must tell if it ever stops working.
- A reply notifies nobody whom it does not name.
- A file that belongs to no post is deleted after a day. A post with files
  cannot be scheduled for later than that.
- The texts of errors are in the language of the account. Only status and
  headers tell what happened.
- A stream tells of new, edited and deleted posts of the timelines one has
  asked for, but not of favourites, boosts or votes, and confirms nothing. It
  can be on another host than the pages.
- An account may use 300 calls in 5 minutes for each token, and 300 that page
  through lists in 15 minutes with all its programs together.
- The account's address can have another domain than the server's pages. mikao
  names it by the pages, and should show the other one too.

## Depends on

Nothing.

## Done when

- Tests against a real Mastodon server cover each part, as those of `make
  test-misskey` do for Misskey.
