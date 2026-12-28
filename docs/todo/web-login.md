# web-login

Add login, logout, sessions and the account settings page.

## Why

Everything but the front page is behind the login.

## Scope

- Session cookie, expiry, list and end of one's sessions.
- Password change.
- Throttling and same-origin checks.

## Design notes

- design.md section 3. Unknown user names must take as long as wrong
  passwords.

## Depends on

- `users-roles`
- `frontend-skeleton`

## Done when

- Browser test of login and logout.
- Tests of throttling and of refused cross-origin requests.
