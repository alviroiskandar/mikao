# web-login

Add login, logout, sessions and the account settings page.

## Why

Everything but the front page is behind the login.

## Scope

- Session cookie, expiry, list and end of one's sessions.
- Password change.
- Throttling and same-origin checks.

## Design notes

- design.md section 3. `VerifyLogin` in `internal/service` checks a
  name and password and takes as long for an unknown name.
- A session stores the `SessionGeneration` of the user that
  `VerifyLogin` returned, and is valid only while `users` has a row with
  that id and `session_generation` that is not disabled. Open WebSockets
  check it again from time to time. After `ChangeOwnPassword` the
  browser gets a new session from the user it returns.
- The operation that creates the session records the login in the audit
  log, in the same transaction.
- Throttle attempts at the current password in `ChangeOwnPassword` too.

## Depends on

- `frontend-skeleton`

## Done when

- Browser test of login and logout.
- Tests of throttling and of refused cross-origin requests.
