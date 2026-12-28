# 4. Misskey accounts

A connection joins one mikao user to one Misskey account on one server.
Two mikao users may connect the same Misskey account; each connection
has its own key and settings.

## Connecting

- **MiAuth**: the user names a server and approves mikao there. mikao
  asks for exactly the permissions it uses, listed below. It accepts the
  callback only from the session that began it, and collects the key
  from the server itself.
- **Pasted key**: the user makes an access token in Misskey's settings
  and enters it with the server's URL.

Misskey also has native login tokens, exactly 16 characters long, which
can change the password and delete the account. mikao refuses them.

| Permission                                | Used for                     |
|-------------------------------------------|------------------------------|
| `read:account`                            | the account itself, home and social timelines, relations to other users, streaming |
| `read:following`, `write:following`       | follow requests; following and unfollowing |
| `read:notifications`, `write:notifications` | notifications; marking them as read |
| `write:drive`                             | uploading attachments        |
| `write:notes`                             | posting, renoting, deleting  |
| `write:reactions`                         | reactions                    |
| `write:votes`                             | votes in polls               |

Local and global timelines, threads, profiles, followers and emoji need
no permission.

A new key is checked by reading the account it belongs to. Misskey has
no way to ask which permissions a key has, but it checks permissions
before parameters: a call that lacks a required parameter fails with
`PERMISSION_DENIED` or `INVALID_PARAM`. Only endpoints that cannot act
without that parameter, such as `notes/delete`, or that only read are
used to test keys.

Misskey checks its limits before the permission, so these calls count
too: `notes/delete` answers a second call within a second with 429,
which says nothing about the permission. mikao then waits a few seconds
at most. A permission is reported as unknown if the limit lasts longer,
or if the account has moved: Misskey then refuses reactions and votes
before it looks at the permission.

### What the installation allows

Two system settings ([section 8](08-data.md)) limit what may be
connected:

- `allowed-servers` lists the servers. By default any is allowed.
- `new-connections` can be switched off, so that no further account can
  be connected.

They hold for everybody, superadmins and the command line included.
`checkNewConnection` in `internal/service` decides. It is called before
the server is asked for anything, and again in the transaction that
stores the connection, since minutes can pass between the two with
MiAuth.

Neither touches a connection that exists: it goes on working, and can be
enabled again and get a new key
([decision](decisions/2026-12-28-settings-for-new-connections.md)). An
administrator who wants it gone disables or removes it.

### Missing permissions

Missing permissions are shown to the user, who may keep the connection
with fewer functions.

## States

- **active**
- **disabled**: by its owner or by an administrator. An owner cannot
  re-enable or remove a connection an administrator disabled, nor get
  around it by connecting the account again.
- **invalid**: Misskey refused the key. The owner supplies a new one,
  which must belong to the same account.

Removing a connection cancels its scheduled posts, asks Misskey to
revoke the key, and deletes it here whether or not that succeeds. The
user is told if the revocation failed. A key needs no permission to
revoke itself with `i/revoke-token`, but it cannot revoke another key.

## Keys at rest

Keys are encrypted with AES-256-GCM, bound to their connection's id so
that a value copied to another row does not decrypt. The encryption key
comes from a file outside the database and carries an identifier, so
keys can be rotated. Losing it means reconnecting every account.

Whoever holds both the database and the key file holds every connected
account. The two must not be backed up together.

## Server addresses

Users choose which hosts mikao connects to, so every connection to
Misskey goes through `internal/netguard`:

- A server is a public DNS name with an optional port, over HTTPS with
  certificates verified. IP addresses and names such as `postgres` or
  `*.internal` are refused without a lookup
  ([reasons](decisions/2026-12-28-server-addresses.md)). The address is
  stored in one normalized form, so the same server is always equal.
- The IP address is checked when connecting, after name resolution, so a
  name cannot be changed between check and use. Every block in IANA's
  special-purpose registries is refused, as is all IPv6 outside
  2000::/3, which includes NAT64 addresses: a host that reaches IPv4
  only through NAT64 cannot use servers without IPv6.
- Redirects are errors, and proxies named in the environment are
  ignored.
- The time to connect and to receive the header is always limited, and
  so is the size of the answer after decompression. Calls also have a
  limit on their total time, WebSockets do not; their client limits the
  size of messages and notices a silent peer.
- Errors have a type for each reason that a user can be told. A refused
  address is kept for the log and never shown, as it describes the
  internal network.

The check cannot recognize internal services on public addresses, such
as the host's own. There, the server must present a valid certificate
for the name before mikao sends a request.

`MIKAO_DEV_MISSKEY_HOSTS`, a comma-separated list of `host:port`, exempts
exactly these from the HTTPS, name and address rules, for local
development instances. It is empty by default. When it is set,
`mikao serve` logs a warning with the list at every start.
