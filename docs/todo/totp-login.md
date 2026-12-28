# totp-login

Add TOTP as a second login step (optional).

## Why

A mikao password opens every connected account.

## Scope

- Setup, recovery codes, reset by administrators and the command line.

## Design notes

- Planned for after the first version.
- The second step goes between `VerifyLogin` and `StartSession`, and its
  attempts are throttled like passwords.

## Depends on

Nothing.

## Done when

- Browser test of setup, login and recovery.
