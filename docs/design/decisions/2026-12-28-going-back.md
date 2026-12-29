# 2026-12-28: pages are kept in the memory of the document

Replaced by [pages stay in memory, and catch up by
themselves](2026-12-29-pages-in-memory.md).

Going back to a timeline shows it as the reader left it. The script keeps
the last ten pages of accounts in memory, each with its entry of the
history, and shows one again once mikao has confirmed that the session
and the account are still good.

Private notes must not outlive the tab or the session. Memory ends with
the document, and a login or logout loads another one. The confirmation
covers a logout in another tab, another user in the same browser and a
connection that was disabled. It is a query of the database and asks no
Misskey server, so going back also works while that is down or limits
calls.

Rejected:

- `sessionStorage`. It survives loading the page again, but also the
  logout, so every way in which a session ends would have to clear it. It
  is written to disk in some browsers, and has little room.
- Loading the page again and only scrolling. The older notes would be
  missing, new ones would have moved the rest, and it costs a call.
- Hiding the page instead of removing it. Its timers and streams would go
  on, and every component would have to cope with not being seen.
- The list in the URL, as `?until=`. It brings back one part, not what
  was loaded around it. The links for reading without the script do this.

Cost: after loading the document again, for example with the browser's
button for it, a timeline begins at its newest notes.
