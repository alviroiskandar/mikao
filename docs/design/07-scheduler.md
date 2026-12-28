# 7. Scheduled posts

mikao schedules posts itself. Misskey can too, but its default policy
allows an account one scheduled note, and automation will need a
scheduler in any case. In exchange, posts scheduled here do not appear
in Misskey's own list, and they are sent late if mikao was not running.

A post is in one of these states:

- **pending**: waiting for its time; can be edited or cancelled
- **sending**: claimed by the scheduler
- **posted**: with the id of the note
- **failed**: Misskey refused it; the reason is shown
- **unknown**: sent, but no answer came
- **cancelled**

The scheduler claims due posts with `FOR UPDATE SKIP LOCKED` and commits
the `sending` state before calling Misskey. A post found in `sending`
after a restart becomes `unknown`: it may or may not have been posted.
It is never sent again by itself. The user looks and decides.

- What is posted is a `service.Post`
  ([section 5](05-misskey-access.md)), with files by their ids.
- A 429 returns the post to `pending` for the time Misskey gives.
- Attachments are uploaded to the account's drive when the post is
  scheduled, not when it is sent.
- The time is stored in UTC and entered in the browser's time zone.
- The text is deleted once the post is posted or cancelled.
