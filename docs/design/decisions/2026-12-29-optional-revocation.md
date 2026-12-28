# 2026-12-29: a server need not let mikao revoke its keys

Misskey 2026.9.0 is the first release in which an access token can revoke
itself with `i/revoke-token`. Before, and in forks based on older releases,
that takes a login token, which mikao refuses to have. Until now mikao asked
for servers where it works. Sharkey does not have it, so no account there
could be used.

mikao now connects accounts on such servers as well. The cost: a key that
mikao gives up stays valid until its owner deletes it in the settings of
the server. That is so after removing a connection, replacing its key or
deleting its user, whoever does it, and also if connecting fails after the
server has given out a key. mikao deletes its own copy as always. But
whoever has got hold of the key, for example from an old backup and the key
file, can go on using it.

- mikao asks the server whether a key can revoke itself, by a call without
  a key or a parameter, which changes nothing. It does not go by name or
  version.
- Whoever connects an account learns of it before they approve mikao or
  hand over a token. Commands say it as well before a key is replaced or a
  connection removed. Pages then say that some servers do not allow it,
  without asking which. Afterwards both tell whether the key was revoked.
- If the server gives no clear answer, mikao says that the key may stay
  valid.
- The answer is not stored. It would be wrong after the server was
  upgraded.

Misskey 2026.9.0 stays the oldest release of Misskey itself that mikao is
tested with and promises to work with. Older ones lack several rounds of
security fixes, and there is a newer release for everybody who runs one.
mikao does not refuse them, as it does not look at versions.

A server must have all endpoints that mikao calls. The endpoint `endpoints`
lists them. If one is missing, no new account can be connected there.
Connections that exist are never refused for that, nor is a server that
does not give the list.

Rejected:

- Asking for a login token, to revoke keys with it. It can do everything,
  up to deleting the account.
- Leaving it to the message after the removal. Then it is too late to
  decide against connecting the account.
- Refusing servers by name or version. Forks take over fixes at their own
  pace, so a version says little about what a server can do.
- Misskey 2026.9.1 as the oldest release, which has further security fixes
  but the same API. mikao does not enforce what administrators should
  install.

The oldest supported release moves when mikao comes to need something
newer. `deploy/misskey/compose.yaml` and this decision change with it.
