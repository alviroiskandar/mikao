# 2026-12-30: the pages next to the first one are loaded ahead

Pages in memory show at once, but only from the second visit on. The first look
at a timeline or at the notifications waited for the account's server, which
takes a second or more if it is far away.

The browser now loads the pages of the menu once the first page shows, and keeps
them like pages that were left. So they are as safe to show as those, and catch
up in the same way. Their number is small and does not grow with use: up to nine
pages for an account whose server has four timelines, two at a time.

They are loaded again when the reader goes there. That is one more request than
without this, but without it a page could be hours old and not say so.

Rejected:

- Loading them on the server together with the document. The first page would
  wait for the slowest of them, or the server would keep pages of users in its
  memory.
- Loading whatever the pointer is over. It helps for less than half a second of
  the wait, does nothing on phones, and each move across a timeline would cost
  calls to the server.
- Keeping them fresh in the background. Whoever leaves a tab open for a day would
  cause calls all day for pages that nobody looks at.
