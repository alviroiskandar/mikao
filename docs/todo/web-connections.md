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

- design.md sections 4 and 6. A MiAuth callback is bound to the session
  that began it.

- The system settings limit new connections; section 4 says how.
  Everything that connects an account must call `checkNewConnection`, for
  a pasted key as well as for MiAuth: before the server is asked for
  anything, that is also when MiAuth begins, and in the transaction that
  stores the connection, which covers the end of MiAuth. Nothing else
  enforces the settings.
- If the second check refuses a key that MiAuth has just given out, the
  key has to be revoked.
- Connections that exist are not affected. Replacing the key of one,
  pasted or by MiAuth, and enabling it do not call the check.
- `ErrConnectionsClosed` and `ErrServerNotAllowed` have their messages and
  exit codes already. Add tests for both ways of connecting, with the
  setting changed between the two checks.

## Depends on

- `connections`
- `system-settings`

## Done when

- Browser test with two accounts on two servers in two tabs.
