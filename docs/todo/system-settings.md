# system-settings

Add system settings, their page and `mikao settings`.

## Why

Superadmins control installation-wide behaviour without a restart.

## Scope

- Typed settings with defaults.
- First settings: allowed Misskey hosts (empty means any), and whether
  new connections may be added.

## Design notes

- design.md section 3: superadmins only.

## Depends on

- `cli-users`
- `web-login`

## Done when

- A change by either way takes effect in the running server.
