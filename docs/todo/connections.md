# connections

Add connecting, checking, disabling and removing Misskey accounts in the
service and on the command line.

## Why

The core of mikao: several accounts per user.

## Scope

- `internal/secret` and key rotation.
- Pasted keys, permission checks, states, revocation on removal.
- `mikao account`.

## Design notes

- design.md section 4. Keys must never appear in logs, errors, JSON or
  the audit log.

## Depends on

- `cli-users`
- `misskey-client`

## Done when

- A ciphertext moved to another row does not decrypt.
- Native tokens are refused.
- An owner cannot get around an administrator's disabling.
