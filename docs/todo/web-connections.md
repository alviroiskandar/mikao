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

## Depends on

- `connections`
- `web-login`
- `system-settings`

## Done when

- Browser test with two accounts on two servers in two tabs.
