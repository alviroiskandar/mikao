# 2026-12-28: mikao groups notifications itself

mikao reads `i/notifications` and groups what belongs together, instead
of reading `i/notifications-grouped`.

Misskey gives a group the id of its oldest member. When somebody else
reacts to the same note, the newest group has one more member and the
same id. mikao could then not

- tell whether something has arrived since the reader loaded the list,
  which it must know before it marks everything as read,
- ask for what is newer without getting a part of the group again.

Both lists have the same limits, permission and types, and both can be
grouped only within one answer.

The price is a larger answer: each reaction comes with the whole note.
One of 30 notifications is far from the size that mikao accepts.

Rejected:

- Comparing the number of members as well. It works for the newest group
  only, and depends on how many were asked for.
- Marking with the call that reads (`markAsRead`). It would mark when a
  page loads, before anybody has seen it.
