# 2026-12-30: deleting what several accounts have posted together

Somebody who deletes a note that several of their accounts have posted mostly
wants all of them gone. The question lists the others, and all are chosen that
can be deleted. Each has a result of its own, as each server decides alone: one
that fails stays in the list with the reason, and can be tried again.

`note_copies` holds which notes belong together: a connection, the id of a note
there, and an id that they share. It is written when an account has posted. The
other tables that know it forget after a week, and people delete old notes too.

Some accounts can post later than others, after a server has refused. The page
sends the key of its draft each time, and the shared id is a hash of that and of
the user. So nobody can join their notes to those of somebody else.

A note that its server does not show is not deleted. The question could not say
what it is.

Rejected:

- Joining old notes that have the same text and about the same time. Two accounts
  can say the same without meaning one thing, and a wrong guess deletes something.
- Finding them by a mark in the notes. Others would see which accounts belong to
  one person.
- Deleting all without a choice. An account can have a text of its own, with its
  own replies.

Two cases are not covered. A note whose outcome was unknown has no id here, even
if its author has said that it is there. And if mikao is killed after a server
has answered and before it has written that down, the note stands alone. Both can
be deleted alone, from the pages of every account.
