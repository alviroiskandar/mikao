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
without that parameter, such as `notes/delete`, are used to test keys.
Misskey checks its limits before the permission, so these calls count
too: `notes/delete` answers a second call within a second with 429,
which says nothing about the permission.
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

- HTTPS only, with certificates verified.
- The address is checked when connecting, after name resolution, so a
  name cannot be changed between check and use. Loopback, private,
  link-local and other special-purpose ranges are refused.
- Redirects are not followed.
- Time and response size are limited.

`MIKAO_DEV_MISSKEY_HOSTS` exempts listed hosts from the HTTPS and
address rules, for local development instances. It is empty by default.
