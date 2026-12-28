# 2026-12-29: a note stays on its server only where the server says so

Misskey lets an author keep a note on its server (`localOnly`), and so do
most forks. Others do not know the wish. They ignore it like every unknown
parameter, and send the note to other servers, from where nobody can take it
back for certain.

Whether a server knows it can be asked: the endpoint `endpoint` lists the
parameters of `notes/create`, without a key. mikao sends a note that is to
stay only if the server has just listed `localOnly`.

- That holds for the wish of the author, and for replies, quotes and renotes
  of notes that stay on their server. Both are refused in the same place,
  whether they come from a page, a command or the scheduler.
- **The server is asked right before each such note**, though the answer is
  also kept for 15 minutes for the composer. An answer of ten minutes ago can
  be wrong if the server was upgraded or replaced by a fork since, and what
  has left cannot be called back. It costs one short call for a kind of note
  that is rare. Other notes do without it.
- **A server that does not say is taken for one that may ignore it.** All
  supported releases say it, so nobody loses anything today. A server that
  hides this is one that mikao knows nothing about.
- **If there is no answer, nothing is sent either**, and a scheduled post is
  tried again like after any failure before it was sent. The note itself would
  most likely fail then, too.

A server can also list the parameter and not follow it. So the note that it
describes afterwards is compared with what was asked for, as is its
visibility, and the author learns of a difference at once. The note is not
deleted by itself: others may have seen it already, and deleting it is for its
author to decide.

Rejected:

- Posting if it is not known, and telling the author afterwards. That is too
  late.
- Relying on the kept answer alone, for the reason above.
- Going by the software or its version. Forks differ, and change.
- Making such a note one for followers instead. They can be on other servers.
