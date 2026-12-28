# 2026-12-28: a button completes MiAuth

After the approval, the Misskey server sends the browser back to a page
of mikao. The account is connected when the reader presses the button on
that page.

A GET must not change anything, because every site can make a browser
send one with the session's cookie. The page that opens is such a GET. A
script that completed the connection by itself would only move the change
one step further.

Rejected:

- Completing it as soon as the page opens. Only the user who began can
  complete a session, and others do not know it, so this would hardly be
  dangerous today. But it would rest on that alone. It would also connect
  the account to whichever user of mikao is logged in, unseen, where
  several share a browser.
- Completing it by itself if the same tab began it, which the tab could
  remember. It saves the button in most cases and adds a second way that
  has to be right.

Cost: one more click for each connection. If the page is closed before
that, the server keeps an access token that nobody has collected. It can
be revoked there.
