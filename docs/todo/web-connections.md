# web-connections

Add the pages for one's connections, MiAuth, the account switcher and
the administrators' view.

## Why

Users connect their accounts in the browser.

## Scope

- Pasted key and MiAuth.
- Routing under `/a/<user>@<host>/`.
- Administrators view, disable and remove.

## Design notes

- design.md sections 4 and 6. `BeginMiAuth` returns the page to send the
  browser to, and the callback passes its parameter `session` to
  `CompleteMiAuth`, which only accepts the user who began. The parameter
  is a secret until then, so it must not be logged.
- `BeginMiAuthAgain` does the same to replace the key of a connection.
- Say in words of mikao why something failed. The text of errors from
  `internal/misskey` is for logs.
- The service checks the system settings for new connections. The pages
  show `ErrConnectionsClosed` and `ErrServerNotAllowed`, which have their
  messages already, and don't offer to connect when that is closed.

## Depends on

Nothing.

## Done when

- Browser test with two accounts on two servers in two tabs.
