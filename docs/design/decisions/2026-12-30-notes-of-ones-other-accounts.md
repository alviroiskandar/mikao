# 2026-12-30: a note of one's own is one's own on the pages of every account

Somebody with accounts on two servers sees what one has written on the pages of
the other too, as a copy. They can delete it there. The account that has written
it does that, and the question names it.

The page finds out whose a note is from the ActivityPub ID that its server gives
it, and the list of the reader's connections. That costs nothing, but a server
could give a note of a stranger the ID of one of the reader's own: they would
press "Delete" below one text, and lose another. So mikao reads the original with
the account that is to delete it, looks whether that has written it, and shows
the start of what is really there. The answer takes one more call, when somebody
wants to delete something.

Rejected:

- Showing the text of the page in the question. That is what a server that lies
  would want.
- Finding the original of each note while a page loads. It would take a call for
  each note, and tell other servers what one reads.
- Going by the name of the author. A server can have the names of its users under
  another domain than its address.
- Doing the same for renotes, reactions and replies. Which account acts there is
  a choice, and not a fact about the note.
