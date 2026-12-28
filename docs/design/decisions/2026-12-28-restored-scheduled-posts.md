# 2026-12-28: restored posts wait unless nothing has happened to them

`restore.sh` compares the scheduled posts of the backup with those of the
database that it replaces, once mikao has stopped. A post that is there in
the same state, with the same version, time and content, stays as it is.
All others become unknown, and wait for their owners.

A backup has posts that have been sent since. mikao would send them again,
and other servers would have both.

Rejected:

- Holding only posts whose time was before the restore. One for next week
  may have been cancelled since the backup, changed, or moved to an earlier
  time and sent. The backup knows none of that.
- Holding all of them. That is what happens on a new host, where the
  database that was replaced is empty. But the most common restore is the
  way back after an upgrade that failed, for which mikao was stopped before
  the backup. Nothing has happened to any post then.
- Asking the servers for the newest notes of each account. Others post the
  same texts, and what is not found may have been deleted.

Cost: on a new host, every post has to be confirmed, or it is never sent.
The pages show how many wait. Whoever restores in another way than with
`restore.sh`, such as from an image of the disk, gets no such protection.
