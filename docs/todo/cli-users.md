# cli-users

Add `mikao bootstrap`, `mikao user` and `mikao audit`.

## Why

The first superadmin can only come from the command line.

## Scope

- Table and `--json` output, exit codes, reading secrets from the
  terminal or standard input.

## Design notes

- design.md section 9.

## Depends on

- `users-roles`

## Done when

- A fresh installation gets its superadmin with one command.
