# 2026-12-29: who finds a note by searching follows the account's setting

On yojo-art an author says of each note who finds it by searching, among
those who can read it: everybody, followers and who has reacted to it, only
who has reacted, or nobody else (`searchableBy`). The account has a setting
for that too. It is up to the client to send the value: a request without it
gets the default of the API, which is everybody. The value goes to other
servers with the note, and some of them follow it.

mikao sends what the account's setting says. If its owner has never chosen
one, or if it cannot be read, mikao sends the narrowest: only the author finds
the note. Renotes are treated alike, and so is a scheduled post at the time
when it is sent.

- Whether a server has the parameter is found out like
  [whether notes can stay](2026-12-29-notes-that-stay.md), but the answer that
  is kept will do. So the first note after 15 minutes can take a call. Where
  the server has it, each note takes one more, for the setting.
- If the server does not tell in time what it takes, the narrowest is sent.
  Misskey ignores it.

The cost: notes of an owner who has never chosen are found less than those
that they write on the pages of the server. They can change that in the
settings of the server, for all notes from then on.

Rejected:

- Sending nothing, and so the default. The owner may have chosen otherwise.
- `null`, which stands for the account's setting in the database. The API
  refuses it.
- Always the narrowest. Who wants to be found could not be.
- Offering the choice for each note. It takes a field in the composer, in the
  command line and in stored posts, for one fork. It can be added when
  somebody misses it.
