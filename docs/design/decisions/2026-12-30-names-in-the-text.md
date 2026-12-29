# 2026-12-30: a reply begins with the names, as text

A reply begins with the names of its author and of all whom the other post
names, as in the clients of Misskey and Mastodon. They are ordinary text, which
one can edit and remove, and what is there counts. This takes the place of the
part on names in
[names and defaults](2026-12-29-names-and-defaults.md): on Mastodon they were a
list beside the text, and mikao wrote them when it posted. A name that somebody
had removed from the text would have come back.

**Private posts keep the list.** It alone says who gets one, on all servers. The
text begins with exactly their names. So nobody is added or dropped by a slip in
a sentence:

- Removing somebody from the list takes their name out of the names in front.
- A name in the text that is not on the list is told of at once, with a button
  that adds the user. Mastodon would send the post to them, so mikao does not post
  it, as before. Misskey does not let users of its own server read it, but
  sends it to those of other servers. It also does so for names in the content
  warning and in the choices of a poll. mikao looks for names as each server
  does, since Misskey finds more of them.
- A name that is missing in the text changes nothing: whoever is on the list
  gets it.
- If a reply that others can see is made private, the list has those who take
  part and whom the text still names. Other names that mikao has written go
  from the front of the text.

**Replies that are not private** have no list. Misskey tells the author of the
other note in any case, Mastodon does not. If the author is not named there,
the composer says that they will not be told.

**Drafts.** Names alone are no draft: nothing is kept, and nobody is asked
before leaving. A draft of an older version gets the names once, as mikao would
have written them. One that was sent already does not, since its key stands
for the text as it was.

The JSON API and the command line are as before: they send `recipientIds`, and
mikao writes the names that the text lacks. Scripts give a text and expect that
those who take part are told.

Rejected:

- Taking the recipients of a private post from its text. Each name would have to
  be looked up while somebody types, and a name that is half removed drops
  somebody without a word.
- Names in the text for private replies only as a list, and as text for others.
  The same reply would look different by its visibility.
- Refusing private notes on Misskey that name somebody else. Other clients allow
  them, and the author can mean it.
