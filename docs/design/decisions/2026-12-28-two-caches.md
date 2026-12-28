# 2026-12-28: answers read with a key go to Redis, others to memory

What Misskey tells one connection is cached in Redis. What a server tells
everybody is cached in the memory of `mikao serve`. Without Redis, the
first kind is not cached at all.

Server details and emoji are in memory because

- a page needs a few URLs out of a list that can take megabytes. Reading
  and decoding it for each page would cost more than the rest of the
  page.
- users choose the servers. In Redis their lists would compete with the
  counters of failed logins, which Redis drops as well when it is full.
- they are needed without Redis too, or every page would fetch the list.

A restart loses them, which costs one call for each server. The command
line starts without them and hardly needs them.

Profiles are in Redis because the command line is another process. When
it follows somebody, the server has to notice, and memory cannot be
reached from outside.

Rejected:

- A second cache in memory for profiles while Redis is down. It would be
  one more place with private data and one more way to show old data, to
  save calls during an outage. Calls at the same time are still made
  once.
- One cache for both kinds, with the connection as an optional part of
  the key. Forgetting it once would show a user what only another one may
  see.
- Deleting single entries after a change. A profile is cached by id and
  by name, a follow changes two of them, and an answer that is on its way
  would be stored after the deletion.
- Showing an old entry while a new one is fetched. Nothing has needed it.
