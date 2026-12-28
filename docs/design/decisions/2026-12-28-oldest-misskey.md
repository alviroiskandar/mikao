# 2026-12-28: Misskey 2026.9.0 is the oldest supported release

It is the first release that has everything the design uses. What it
added is `i/revoke-token` for access tokens: before, only a native login
token could revoke a key, so removing a connection would leave a working
key behind on the server (section 4). The other endpoints of the first
version are older. Comparing the definitions of their parameters,
permissions and answers in 2026.9.0 and 2026.12.1 showed no difference
that matters to mikao.

Rejected:

- An older release, with revocation as an optional function. It adds a
  case to explain to users, for servers that also lack several rounds of
  security fixes.
- 2026.9.1, which has further security fixes but the same API. mikao
  does not enforce what administrators should install.

The oldest supported release moves when mikao comes to need something
newer. `deploy/misskey/compose.yaml` and this decision change with it.
