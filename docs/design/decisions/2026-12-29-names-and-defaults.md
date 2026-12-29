# 2026-12-29: mikao names recipients, and shows the defaults of an account

On Mastodon, a post tells nobody of itself but those whom its text names. That
is so for replies, and for private mentions it decides who can read them. What a
post does not say follows the settings of the account.

(Since 2026-12-30, the composer has
[the names in the text](2026-12-30-names-in-the-text.md). What follows is so for
private mentions, the JSON API and the command line.)

**Names.** The recipients are a list, as with Misskey, and mikao writes the names
that the text lacks in front of it. For a reply, the list begins with its author
and all whom the other post names.

- The composer shows the list before anything is sent, and each name can be
  removed. The names count as characters there, as they do on the server.
- A private mention goes to the list and to nobody else. If the text names
  another user, nothing is posted. mikao looks for such names itself and also
  sends `allowed_mentions`, with which the server refuses them. Mastodon does
  not document that parameter, so it is not relied on alone, and a test with
  real servers tells if it stops working.
- Afterwards mikao compares whom the server has told with the list, and says so
  if they differ.

**Defaults.** The composer begins with the visibility that the account has set on
its server, or with the widest that the other post allows if that is narrower.
It shows this, and the language and the mark for sensitive files that are set
there. All three are always sent, so the server decides none of them unseen. A
scheduled post keeps the language of the time when it was scheduled. The
language cannot be chosen.

With Misskey, the composer begins with "public", or with the visibility of the
other note. Misskey's own client keeps such settings for itself.

One setting still counts unseen: who may quote a new post.

Rejected:

- Names in the text field, as Mastodon's own client does it. Removing one there by
  mistake changes who gets a private mention, and a name in the middle of a
  sentence adds somebody.
- Beginning with "public" everywhere. Somebody whose account posts for
  followers would have to think of it each time.
- Leaving out what the author has not chosen. The server would use settings that
  may have changed since the composer was opened.
