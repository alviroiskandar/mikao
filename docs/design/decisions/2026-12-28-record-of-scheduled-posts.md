# 2026-12-28: a scheduled post is its own record of being sent

A note that is posted at once has a row in `submissions`, committed before
Misskey is asked ([decision](2026-12-28-posting-once.md)). A scheduled
post has a row already. That row says `sending` before Misskey is asked,
and the post gets none in `submissions` for that.

- Whether a post is still wanted, whether the account may still be used,
  and that it is being sent have to be decided at one moment. With two
  tables, each could say something else after a crash.
- `submissions` forgets a key after a week. An unknown post waits until its
  owner decides, however long that takes.

The state is written after everything has been read that sending takes, not
when the post is picked up. Otherwise a slow server would make posts
unknown that were never sent, and nobody could cancel them meanwhile.

Scheduling itself uses `submissions`, with the key of the draft: it is the
same question whether a request is a repeated one.

Rejected:

- Posting with a key made from the id of the post. The key would have to
  change with each attempt after a refusal, so the row would have to tell
  which attempt is the last one, and be the record again.
- A lock of the database that is held while the post is sent, which shows
  that the sender lives. It takes a connection to the database for each
  post, and a transaction would be open while Misskey is asked. If the
  connection breaks, a sender that lives looks dead.
- A sign of life from the sender every few seconds. It ends when the
  process does, like the limit of time, and needs a limit as well.
