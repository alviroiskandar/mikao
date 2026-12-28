# 5. Misskey access

## Calls

- Keys travel in the `Authorization` header, never in a URL. That holds
  for the WebSocket too.
- A read is repeated once if the connection or a gateway failed. A write
  is never repeated: `notes/create` has no idempotency key, so a retry
  after a timeout could post twice.
- The outcome of a write is known if no connection was made, if Misskey
  confirmed it, or if it was refused with a status from 400 to 499 except
  408. Anything else is reported to the user as unknown: a lost or broken
  answer, a redirect, and every status from 500 on. That includes
  Misskey's own internal errors, since it can fail after it has made a
  note. An upload cut short stores nothing.
- What makes a note is asked for with a key, so that it is not posted
  twice (below).
- Collecting the key of a MiAuth session counts as a write, as Misskey
  gives it out only once.
- Only Misskey's own error codes say that a key is refused or lacks a
  permission. A proxy in front of the server may send the same status for
  other reasons.
- An answer may have 1 MiB, or 8 MiB if it is a list. In a sample of
  eight public servers the largest list of emoji had 3.8 MB, for 14700 of
  them, and the largest server details 8 kB.
- At most 16 calls run at once for a user, whatever they are for:
  connecting and checking accounts, MiAuth, timelines, writing. Further
  ones wait, and fail as "busy" if the request ends first. This bounds
  the memory that the answers of a user's own servers can take, also for
  reads that go on when nobody waits for them. Three things are apart:
  server details and emoji have limits of their own (below); uploads can
  take long, so they would hold up everything else; and access tokens
  must be revoked whatever else goes on. The last two have short answers.
- There is no such limit for all users together, as only administrators
  create users.
- Elements of a list that cannot be understood are left out, and paging
  continues after them.
- Misskey counts most limits per account and endpoint, across all of an
  account's clients. A refused call counts as well. After a 429 mikao
  waits for `Retry-After` and shows the user when the action is possible
  again.
- Notifications are read with `markAsRead` false. They are marked as
  read only when the user has seen them.

## Notes

`internal/service/notes.go` reads lists of notes in both directions. A
request names a note and asks for those before it, or for those directly
after it. Any list that Misskey pages by the ids of notes can use it.

- A page can have fewer notes than asked for without being the last one.
  A list has ended when Misskey answers nothing.
- What follows a note in a timeline is searched in its 100 newest notes.
  Misskey's own answer comes from its database, where it leaves out
  replies that the newest part shows: one's own to others in the home
  timeline, and those to oneself in the local one. An administrator can
  also turn that answer off.
- If the 100 newest do not reach back to the note, mikao takes Misskey's
  answer. Such replies are missing then, and without an answer the notes
  between are.
- The local, social and global timelines can be turned off, by the server
  or by a role of the account. This is an error of its own.

Notes leave the service as Misskey sends them, completed with what only
the account's server knows: the URLs of its own emoji and notes. Whatever
reads notes passes them through `complete` or a `completion`. That looks
up all emoji of an answer at once, and refuses an answer that contains
the key.

`api.NewNote` is the one conversion to what pages and `--json` get. It is
in `internal/api` because both use the types of that package, and because
it needs nothing but the note. It sorts the reactions, leaves no list or
map null, hides what the account may not read, and tells notes that are
gone from those that were not loaded. Misskey sends details of a note, of
the original of a renote, and of that one's original. Only there does a
missing note mean that it was deleted.

### What a look costs

| What                                  | Calls to the server           |
|---------------------------------------|-------------------------------|
| a page of a timeline                  | 1                             |
| newer notes                           | 1, or 2 if there are more than 100 |
| a thread                              | 2, or 3 if the note is a reply |
| the replies to its replies            | 1 for each of up to 5 replies that have any |
| more replies                          | 1                             |
| going back to a page                  | 0                             |

The list of emoji comes on top, once in 15 minutes for each server.
Misskey itself does not limit these endpoints; a proxy in front of it may.

## Writing notes

`service.Post` is the content of a note, a reply or a quote. It can be
stored as JSON and posted later: files are named by their ids in the
account's drive, recipients by theirs on the server, and the end of a poll
counts from the time of posting.

### Posting once

`Post` and `Renote` take a key that the caller makes up for each note
([decision](decisions/2026-12-28-posting-once.md)). The table `submissions`
has a row for it before Misskey is asked.

| What became of it        | The same key again                         |
|--------------------------|--------------------------------------------|
| it was posted            | gives that note                            |
| Misskey refused, or nothing was sent | posts, as the row is deleted   |
| it is being sent         | `ErrStillSending`                          |
| nobody knows             | `ErrOutcomeUnknown`, without asking Misskey |
| the content was another  | `ErrKeyUsed`, whatever became of it        |

- A row that says for two minutes that it is being sent is from a process
  that has ended, so nobody knows. Posting itself takes a minute at most.
- Posting goes on if the browser goes away. Otherwise closing a tab would
  make the outcome unknown.
- Once Misskey has made a note, nothing is an error any more. If it
  describes the note in a way that cannot be shown, the answer has only its
  id.
- Rows are removed after a week. They have hashes of the key and of the
  content and the id of the note, but no text.

Reactions need no key: the same one twice is refused, and mikao takes that
for success. Neither do votes and deletions, which happen once at most.

### Who sees it

Before a reply, quote or renote, the service reads the other note and
allows only what `audienceFor` returns. That costs one call, and holds for
pages, commands and whatever comes later.

- A reply, quote or renote is never visible to more people than the other
  note. Misskey has the same rule, but changes the visibility without a
  word.
- A reply in a channel must be public. Misskey publishes it even if it was
  asked for a direct one.
- Direct notes cannot be quoted or renoted, and those for followers only
  by their author. What stays on its server does so with its replies.
- Misskey sends a direct reply to the author of the other note only, and to
  whom the text mentions. `ReadComposer` returns the others who take part,
  up to 20, so that they can be named and included.
- mikao deletes only what the account itself has written. Misskey lets
  moderators delete the notes of others.

A renote is taken back by deleting it by its own id. Misskey's
`notes/unrenote` would delete the account's quotes of the note too.

After a reaction or a vote the note is read again, since Misskey takes a
heart for a reaction that it does not accept.

### Uploads

A file is passed on while it is read and never kept, neither in memory nor
on disk. Its size must be known in advance. It is limited to what the
server says, and to 1 GiB. A user uploads three files at once; further
ones wait for up to 30 seconds. Misskey accepts 120 files an hour. A file
that is not used in the end stays in the account's drive.

The limits of a server for texts and files come from its details, for
which nobody waits longer than two seconds. Without them, Misskey decides.

## Caching

Answers are cached briefly to absorb repeated page loads. `internal/cache`
has two parts, for what depends on who asks and for what does not
([decision](decisions/2026-12-28-two-caches.md)).

| Answer         | Kept for   | Where  | Reason                          |
|----------------|------------|--------|---------------------------------|
| profiles       | 1 minute   | Redis  | going back and forth between pages; what the user does in other programs shows soon |
| server details | 15 minutes | memory | only an administrator changes them |
| emoji          | 15 minutes | memory | the same, and big servers have thousands |

Everything else is asked for each time. Timelines, threads and
notifications must be fresh. The account itself has the number of unread
notifications. When a server is connected, its address is checked with a
new call.

### Per connection

- Everything read with a key is stored under the connection and the
  generation of its key. No other connection finds it, even one to the
  same account, and neither does the connection once it has a new key.
- The cache is reached only through the account that `useConnection`
  hands out, so the database decides first whether the actor may use it.
- After a change that shows in a cached answer, such as following
  somebody, the operation calls `changed`, also if the outcome is
  unknown. That makes all entries of the connection invalid, for every
  process. An answer that is still on its way is not kept either, but
  another process may show it to those who already wait for it. If Redis
  cannot be told, this process does without the connection's entries
  until they have expired; others may show an old one until then.
- Errors are not cached.
- An answer that contains the key is refused.
- An entry has a mark of the type it holds, so an entry of another
  version of mikao counts as missing.

### Per server

- These calls are made without a key. The function that makes them is
  told only the server.
- The list of emoji has their categories, aliases and restrictions too,
  for choosing one.
- Users choose the servers. An entry is counted for the user who caused
  it. Someone who brings in too much loses their own entries first, and
  the emoji of one server are cut at a fixed size.
- At most 2 of these calls run at once for a user, and 8 in all, for
  details and emoji together. A call counts until its answer has been
  read and decoded, also when nobody waits for it any more. So slow
  servers with long answers cannot fill the memory. The numbers are those
  of one process.
- Further calls wait: first for the user's own, then for those of
  everybody, up to 30 seconds each. A call ends after 30 seconds. A user
  whose servers are slow thus waits for themselves, and others wait only
  while all 8 places are taken, which takes four such users. A server
  that was not asked for lack of time is not marked as failed.
- A failure is kept for 30 seconds, so that not every page waits for a
  server that is down.
- Notes name custom emoji of the account's server, and `emojiURLs` finds
  their URLs in memory. It waits two seconds at most for the list. The
  page is then shown without the emoji, and the next one has them. That
  holds while the call waits for others, too.

Within a process, the same question asked several times at once makes one
call. It goes on if whoever asked first gives up.

## Streaming

`mikao serve` keeps one WebSocket to Misskey for each connection that
some browser tab is watching, and passes its events to all of those
tabs. It closes the socket shortly after the last tab goes. When it
reconnects after a failure it waits increasingly long, and tells the
tabs to fetch what they missed.

Misskey answers 401 to a WebSocket whose key is wrong or lacks
`read:account`. It does not always end an open one when its key is
revoked: 2026.12.1 closes it with code 1008, 2026.9.0 keeps sending. So
mikao closes the socket itself when a connection is disabled or removed.

Browsers receive events over a WebSocket rather than server-sent
events: over HTTP/1.1 a browser opens at most six connections to a
site, which several tabs of several accounts would exhaust.
