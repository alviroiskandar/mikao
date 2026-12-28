# users-roles

Add users, roles and permission checks to the service layer, with
password hashing and the audit log.

## Why

Every operation needs an actor and a decision whether it is allowed.

## Scope

- Create, edit, disable, delete, change role, reset password.
- `internal/authz` with the role matrix.
- Audit log table and writing to it in the same transaction.

## Design notes

- design.md section 3. The last enabled superadmin is protected, also
  when two requests race.

## Depends on

- `database-base`

## Done when

- Tests cover every cell of the role matrix.
