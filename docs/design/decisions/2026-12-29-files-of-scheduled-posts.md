# 2026-12-29: no post with files later than Mastodon keeps them

A Mastodon server deletes a file about a day after its upload if no post has
it. mikao uploads the files of a scheduled post when it is written, as it keeps
none itself. So a post with files cannot be scheduled there for later than 23
hours after the upload of the oldest one: a post may go out an hour late.

- The time of the upload is in the id of a file, by the clock of the server.
  What a client says about it does not count.
- Whoever chooses a later time is told the latest possible one. The composer
  shows it as soon as a post with files gets a time.
- Before every post, scheduled or not, each file is looked up. If one is gone,
  nothing is posted, and a scheduled post fails and says why.
- The server refuses a post that names a file which it does not have, so
  nothing goes out without its files even if one is deleted after that look.

Misskey keeps files in the drive of the account, so nothing changes there.

Rejected:

- Keeping the files in mikao until the time has come. mikao would store what its
  users upload, with all that belongs to it: space, limits, backups, deleting,
  and somebody who is responsible for the content.
- Uploading late, from the browser. It would have to be open at that time.
- The scheduled posts of Mastodon itself, which keep their files. mikao would
  have two kinds of scheduled posts, with different rules for changing them and
  for what happens if one fails
  ([decision](2026-12-28-own-scheduler.md)).
