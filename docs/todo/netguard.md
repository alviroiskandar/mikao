# netguard

Add the guarded HTTP and WebSocket dialer for hosts named by users.

## Why

Without it, a server URL could reach services inside the host's network.

## Scope

- Address check at connection time, HTTPS only, no redirects, limits on
  time and size.
- Exemption by `MIKAO_DEV_MISSKEY_HOSTS`.
- Parsing and normalizing server URLs.

## Design notes

- design.md section 4. Consider IPv4-mapped IPv6, NAT64 and proxy
  environment variables.

## Depends on

- `go-skeleton`

## Done when

- Tests refuse every special-purpose range, by address and by name.
