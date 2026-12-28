# misskey-client

Add the Misskey API client with typed answers, errors and rate limit
handling.

## Why

All features use it.

## Scope

- Types for users, notes, notifications, emoji, drive files, polls.
- Errors for refused key, missing permission, rate limit, unknown
  outcome.
- Read retries; no write retries.

## Design notes

- design.md section 5. Unknown fields and values must not break
  decoding.

## Depends on

- `netguard`
- `misskey-dev`

## Done when

- Integration tests pass on both local instances.
