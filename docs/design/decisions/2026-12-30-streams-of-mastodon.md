# 2026-12-30: mikao asks Mastodon for what its streams do not tell

Streams of Mastodon servers go through the hub that those of Misskey go
through, and pages cannot tell the two apart. But Mastodon does not tell of
favourites, boosts, votes and replies, nor that notifications were read in
another program. So as long as somebody has a page of the account open, mikao
asks once a minute

- for up to 100 of the posts that show, 20 in a call, those first that it has
  not asked for the longest, and tells pages only of what has changed, and
- for the number of unread notifications, which takes two calls, as it did
  before there were streams.

An account has 300 calls in 5 minutes for each token. This takes at most 35 of
them, for all pages, columns and tabs of a connection together. Posts that need
another call when they arrive, since they reply to something or quote, may take
20 a minute. Beyond that they show without what is missing.

The numbers on a page are thus up to a minute old, or a few minutes if it shows
more than 100 posts. What the reader does shows at once.

Mastodon also confirms nothing. mikao says that a list is live once the server
has answered a ping and a second has passed without an error, and then asks for
what came before. If the server took longer than all that, a post could be
missed.

Rejected:

- Leaving the numbers as they are until the page is loaded again. Pages stay
  open for hours, and those of Misskey accounts do change.
- Reading a post again whenever a notification is about it. That would only do
  for one's own posts.
- One stream for each list, as the server offers them. The one of the account
  has the home timeline and the notifications, and the only news of changed and
  deleted posts on other pages.
