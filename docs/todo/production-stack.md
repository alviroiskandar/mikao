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
- `MIKAO_ORIGIN` must be set, and `MIKAO_DEV_MISSKEY_HOSTS` must not.
- The reverse proxy compresses answers: mikao does not, and the script
  is three times as large without.
- Compose does not restart an unhealthy container, so a renderer stuck
  in a loop needs something else to end it.

## Depends on

- `web-connections`

## Done when

- Following the guide on a fresh host gives a working installation.
