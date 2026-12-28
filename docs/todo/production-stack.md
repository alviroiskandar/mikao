# production-stack

Add the production compose file, image, secrets in files and a setup
guide.

## Why

mikao is to be used, not only developed.

## Scope

- Reverse proxy example, backup notes, upgrade steps.

## Design notes

- The encryption key must not be backed up with the database.
- `MIKAO_KEY_FILE` must belong to the user of the container or be readable
  by its group, and not by others. `mikao key add` replaces the file, so
  mount its directory and not the file alone.
- The database password is a file, `MIKAO_DATABASE_PASSWORD_FILE`; a URL
  that contains it is refused.
- The reverse proxy should not log the query of
  `/settings/connections/miauth`, which has a secret (design section 4).
- `MIKAO_ORIGIN` must be set, and `MIKAO_DEV_MISSKEY_HOSTS` must not.
- `MIKAO_TRUSTED_PROXIES` must have the address of the reverse proxy, as
  mikao sees it. Otherwise all users count as one client, and a
  stranger's failed logins hold up everybody. The proxy must append to
  `X-Forwarded-For` or replace it.
- The reverse proxy should send `Strict-Transport-Security`.
- The reverse proxy compresses answers: mikao does not, and the script
  is three times as large without.
- Compose does not restart an unhealthy container, so a renderer stuck
  in a loop needs something else to end it.

## Depends on

Nothing.

## Done when

- Following the guide on a fresh host gives a working installation.
