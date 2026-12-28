# web-admin-users

Add the administration pages for users and the audit log.

## Why

Admins work in the web interface, not on the command line.

## Scope

- List, create, edit, disable, delete, reset password, change role.

## Design notes

- Pages offer only what the role allows; the service decides regardless.

## Depends on

- `web-login`

## Done when

- Browser test as admin and as superadmin.
