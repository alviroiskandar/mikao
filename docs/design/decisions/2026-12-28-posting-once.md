# 2026-12-28: a key for each note, remembered in the database

Whoever asks mikao to post or renote makes up a key for that note. mikao
writes the key into PostgreSQL before it asks Misskey, and never asks
twice for one key.

Misskey's `notes/create` posts a note each time it is called. A double
click, a proxy that repeats a request, or somebody who presses the button
again after a lost answer would post twice, which cannot be undone: other
servers have the second note already.

The key belongs to the draft, not to the click. It is stored with the
draft in the browser, so a reload or a second tab with the same draft uses
it too.

Rejected:

- Only disabling the button. That does not help if the answer gets lost,
  which is when people try again.
- Redis or the memory of the process. A restart of mikao is a common
  reason for a lost answer, and just then the key would be gone. Redis
  drops what it likes when it is full.
- Recognizing the same text within some time. Two notes with the same text
  can be meant, and an edited one would be posted twice.
- Looking for the note in the account's newest notes after an unknown
  outcome. Misskey may still be working on it, so not finding it proves
  nothing, and other programs post the same text. The reader can judge
  that; mikao shows where to look.
