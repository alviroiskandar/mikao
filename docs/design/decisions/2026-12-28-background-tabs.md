# 2026-12-28: tabs in the background have no stream

A tab that has been in the background for a minute closes its stream. When
it shows again, it opens another one and loads what it has missed.

- People leave many tabs open. Each would have a connection to mikao, and
  each account one to its server, for days.
- Misskey shows an account as online while it has a WebSocket. That should
  mean that somebody is there.
- A stream counts as use of the session. A tab that nobody looks at would
  keep the session from ending for lack of use, which the limit is for.
  mikao asks for unread notifications only while a tab shows, for the same
  reason.

The price is one or two calls and a second or two when somebody comes back
to a tab. After a long time there can be more new notes than are added by
themselves; the page says so.

Rejected:

- Keeping the stream and only not counting it as use of the session. The
  other two reasons remain.
- Closing it at once. Going back and forth between two tabs would cost a
  connection each time.
