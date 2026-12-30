# 2026-12-29: marking as read moves the marker of a Mastodon account

Mastodon keeps the id of the last notification that was read, for all programs
of an account. mikao sets it to the newest one that the user has seen, under the
same conditions as with Misskey, and only if there are no newer ones.

- It looks where the marker is and never moves it back, which Mastodon would
  allow. That takes one more call. If another program moves it between the
  two, some that were read there can become unread again. The other way around,
  that something counts as read which nobody has seen, does not happen.
- It never moves the marker beyond the newest notification that exists, or some
  would count as read before they arrive. That takes another call.
- Everything before the newest one counts as read, also what is on older pages.
  That is so with Misskey, and in Mastodon's own client.

The marker belongs to the scope `write:statuses`, with which one can also write
and delete posts. There is no narrower one, and `write:notifications` does not
do. mikao asks for it although it does not write posts yet, and says why where
the user approves it.

Rejected:

- Leaving out the marker until mikao writes posts. The number of unread
  notifications would never go down, or mikao would need one of its own, which
  no other program knows.
- Two applications, one with the scope and one without, to let users choose.
  Most would have to approve twice, for something that the next step needs in
  any case.
- Dismissing notifications one by one. Mastodon deletes them then.
