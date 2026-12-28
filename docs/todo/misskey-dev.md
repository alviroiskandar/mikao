# misskey-dev

Run two local Misskey instances with scripted accounts and access tokens
for development and tests.

## Why

The client must be tested against the real API, and against more than
one server.

## Scope

- Compose profile with the current release and an older one; choosing
  the oldest supported release and documenting it.
- A script creating an administrator, users, tokens and sample notes,
  safe to run twice.
- A Make target running the tests that need Misskey.

## Design notes

- design.md section 10. One pair of instances is shared by all work
  trees; tests create their own accounts.
- The first account is made with `admin/accounts/create`;
  `miauth/gen-token` with its native token makes access tokens.

## Depends on

- `go-skeleton`

## Done when

- One command brings both up with usable tokens.
- A smoke test reads `/api/meta` and `/api/i` on both.
