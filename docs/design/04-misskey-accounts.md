# 4. Misskey accounts

A connection joins one mikao user to one Misskey account on one server.
Two mikao users may connect the same Misskey account; each connection
has its own key and settings.

## Connecting

- **MiAuth**: the user names a server and approves mikao there. mikao
  asks for exactly the permissions it uses, listed below, and collects
  the key from the server itself. Only the user who began can complete
  it, once and within half an hour. Whoever knows the MiAuth session can
  collect the key, so only its hash is stored. A key that was collected
  but cannot be used is revoked, since nobody else knows of it.
- **Pasted key**: the user makes an access token in Misskey's settings
  and enters it with the server's URL.

Before either, mikao looks at the server:

- It must have all endpoints that mikao calls, by its own list. That is
  asked only for new accounts: connections that exist go on as they are. A
  server that does not give the list is not refused.
- mikao asks whether it lets a key revoke itself. If not, or if that is not
  clear, whoever connects the account is told so and decides, before they
  approve mikao or hand over a key
  ([decision](decisions/2026-12-29-optional-revocation.md)).

### Coming back from the server

The server sends the browser to `/settings/connections/miauth` with the
MiAuth session in the URL. Until the key has been collected, the session
is as good as the key.

- That page shows itself and does nothing, since every site can open it.
  A button on it, which names the user of mikao who gets the account,
  completes the connection with a request of its own
  ([decision](decisions/2026-12-28-miauth-button.md)).
- Its script takes the session out of the URL before anything else, so
  it does not stay in the history of the tab. The tab keeps it in its
  `sessionStorage` until it is used. It is not in the page's data, so the
  renderer does not get it.
- The page is sent with `Referrer-Policy: no-referrer`, or the requests
  for its files would name the URL.
- It is the one page about one's own data that does not redirect to the
  login: the redirect would write the session into another URL. It links
  to the login instead, and goes on afterwards.
- mikao never logs the query of a URL. A reverse proxy might, so it
  should not for this page.

The address of that page begins with `MIKAO_ORIGIN`. Without it, mikao
takes the `Origin` which the browser sends with the request that begins
MiAuth. The browser sets it to where it sees mikao, with the scheme, and
no other site can choose it. It must be HTTPS, or HTTP on localhost. The
`Host` of the request and the `X-Forwarded-` headers are not used: a
proxy may change the one, and anybody can send the others.

MiAuth itself does not protect somebody who approves a request that
another person began and sent to them. The server's page shows the
address to come back to, but not who began.

Misskey also has native login tokens, exactly 16 characters long, which
can change the password and delete the account. mikao refuses them before
it sends anything, and so whatever has other characters than letters and
digits, which might be a password.

Before a key is sent, the server must say that its own address is the one
the user gave. Many servers also answer at another port of their proxy.
One account could then be connected twice, and the second connection
would get around an administrator who disabled the first.

An owner can connect an account only once, and `<user>@<host>` names one
of their connections. The host includes a port that is not the default.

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

A new key is checked by reading the account it belongs to. That needs
`read:account`, so a key without it is refused. Misskey has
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

### Mastodon servers

Accounts on Mastodon servers are connected with the same form. Nothing new
appears by itself with them yet, which pages and `mikao account add` say
beforehand ([section 5](05-misskey-access.md#mastodon-servers)).

A server that does not answer like Misskey is asked whether it is Mastodon.
Both the name of its software and the number of its API must say so. One that
answers like both counts as Misskey. Other software is refused by name.

- mikao registers an application at the server, one for each of its users and
  each address to come back to
  ([decision](decisions/2026-12-29-mastodon-applications.md)). Before each
  approval it asks whether the server still knows it.
- The user approves on the page of the server, which always shows who is
  logged in there, also if they have approved mikao before.
- The browser comes back to the same path as with MiAuth, so everything in
  "Coming back from the server" holds here too, and whoever keeps the query of
  that path out of the logs of a proxy need not change anything.
- mikao gets the token with the code from the URL, the application's secret
  and a verifier (PKCE), which never leave it otherwise. The answer names the
  scopes. mikao stores them as the permissions they stand for, since the
  server does not tell them again.
- There are no pasted tokens. On the command line, the server shows a code
  instead of sending the browser anywhere.

An approval belongs to the user of mikao who began it. It is good for one use
and half an hour, of which the server gives ten minutes to the code. A user
has ten at most. These are the ways to misuse one, and what is against them:

| Somebody                                  | is stopped by                  |
|-------------------------------------------|--------------------------------|
| sees the URL to which the browser comes back | the verifier and the secret, which the URL lacks, and the login of the user |
| sends a user the URL of an approval of their own, or the user's browser there | the approval, which only its user can complete, with a button |
| puts the code of another user or approval into their own | the application, which each user has for themselves, and the verifier |
| runs a server and sends the browser on to another one, to be given its code | the parameter `app` of the address to come back to, which each application has for itself. mikao compares it with the approval before it sends the code |
| uses a URL again, or two at once          | the approval, which is deleted by the first use, whatever comes of it |

These are the scopes, and the permissions that they stand for:

| Permission            | Scopes                                      | Used for |
|-----------------------|---------------------------------------------|----------|
| `read:account`        | `read:accounts`, `read:follows`, `read:search`, `read:statuses` | reading everything but notifications, also follow requests |
| `read:notifications`  | `read:notifications`                        | notifications, how many are unread, and how many are held back |
| `write:notifications` | `write:statuses`                            | marking notifications as read |
| `write:following`     | `write:follows`                             | following, unfollowing, answering follow requests |
| `write:notes`         | `write:statuses`                            | posting, boosting, deleting |
| `write:drive`         | `write:media`                               | uploading files and describing them |
| `write:reactions`     | `write:favourites`                          | making posts favourites, and taking that back |
| `write:votes`         | `write:statuses`                            | voting |

The marker of notifications belongs to `write:statuses` too, and there is
nothing narrower ([decision](decisions/2026-12-29-mastodon-marker.md)). A stream
needs `read:statuses` and `read:notifications`, so live updates will not take
another approval.

#### When mikao comes to need more

An application cannot ask for more than it was registered for. So with more
scopes, mikao registers another one, and connections from before have a token
that lacks some:

- They go on as they were. What a connection lacks follows from the permissions
  that are stored with it, so its page says it at once, without a check, and
  leads to a new approval. So do pages and commands that need what is missing.
- `beginUse` refuses with `ErrApprovalNeeded` what the token does not allow,
  before the server is asked, and the number of unread notifications is not
  asked for.
- A new approval replaces the token and nothing else: the connection keeps its
  id, and with it everything that belongs to it. It must be by the same account.
- The old token is then revoked with the secret of its own application, unless
  another connection has it too (below). mikao forgets that application once no
  connection and no approval that was begun needs it. The server keeps it.

#### Names

An account is `<user>@<host>`, as for Misskey, with the host of the server's
web pages: the one that the user has entered, and that the server confirms as
its own by the `issuer` of its OAuth metadata. So no server can give an
account a name on another one, and the name is unique for an owner. mikao's
URLs and commands have it too, and `allowed-servers` means this host.

People on the fediverse may know the account by another name: a server can
have its accounts under `example.com` and its pages under
`social.example.com`. That domain is only what the server says. The profile of
a user of the account's server shows this name too, as the one on other
servers, and nothing else uses it. The form for connecting says that the
address of the pages is wanted.

#### One token, several approvals

Mastodon gives an application the same token again if the same account
approves the same scopes, as long as that token is valid. So before mikao
revokes a token, it compares it with those of the user's other connections on
the server. If another one has it, it stays. If mikao cannot read one of them,
it stays too, and that is told.

A token could also be given out anew while mikao is about to revoke it. So
whoever gets or gives up a token of a user on a server first reserves that, in
the table `oauth_reservations`; others wait up to 15 seconds and are then
told that mikao is busy. All that is done meanwhile takes less than the three
minutes after which a reservation ends by itself. No transaction is open
during that time.

### What the installation allows

Three system settings ([section 8](08-data.md)) limit what may be
connected. [Configuration](../admin/configuration.md#system-settings) has
their values and defaults:

- `allowed-servers` lists the servers, of any kind. By default any is allowed.
- `new-connections` can be switched off, so that no further account can
  be connected.
- `connections-per-user` is how many connections a user may have.
  Disabled and invalid ones count.

They hold for everybody, superadmins and the command line included.
`checkNewConnection` in `internal/service` decides. It is called before
the server is asked for anything, and again in the transaction that
stores the connection, since minutes can pass between the two with
MiAuth. Two connections made for one user at the same time wait for each
other there, so that the second counts the first. The page for
connections does not offer what would be refused.

None of them touches a connection that exists: it goes on working, and
can be enabled again and get a new key
([decision](decisions/2026-12-28-settings-for-new-connections.md)). An
administrator who wants it gone disables or removes it.

### Missing permissions

Missing permissions are shown to the user, who may keep the connection
with fewer functions. The page says in words what each is for.

## States

- **active**
- **disabled**: by its owner or by an administrator. An owner cannot
  re-enable or remove a connection an administrator disabled, give it a
  new key, or get around it by connecting the account again. An
  administrator cannot enable what the owner disabled. The command line
  disables as an administrator, and enables whoever it was.
- **invalid**: Misskey refused the key. The owner supplies a new one,
  which must belong to the same account. If the old one works again when
  it is checked, the connection is active again.

These are stored as separate facts, and the state shown is the first
that applies: disabled by an administrator, by the owner, invalid. When
one is undone, the others remain
([decision](decisions/2026-12-28-connection-state.md)).

## Using a connection

Every operation on a Misskey account gets the account from
`useConnection` in `internal/service`, and with it the client and what is
cached for the account (section 5). It admits only the owner and the
command line, only while the connection is active; for anybody else the
connection does not exist. It records the use by the command line before
it happens, and makes the connection invalid if Misskey refuses the key.

A running server may hold a WebSocket open with a key (section 5).
Whatever can make a connection unusable, or give it another key, calls
`endsAccess`, which has the server look again whether it still may.

## The end of a key

- **Removing a connection** asks Misskey to revoke the key, and then
  deletes the connection with its scheduled posts, whether or not that
  succeeded. This goes on if the browser is closed meanwhile. If an
  administrator disables the connection during that time, it stays, with
  a key that no longer works if the server has revoked it.
- **Replacing a key** revokes the old one afterwards, unless it is the
  same.
- **Deleting a user** deletes their connections and scheduled posts with
  them and then asks the servers to revoke the keys
  ([decision](decisions/2026-12-28-keys-of-deleted-users.md)).

Some servers do not let a key revoke itself. Then it stays valid until its
user deletes it in the settings of the server. Pages and commands say so
before a key is replaced or a connection or user is removed.

Afterwards, whoever asked for it is told which keys may still be valid;
their user can revoke them in Misskey's settings. Where a key can revoke
itself with `i/revoke-token`, it needs no permission for that, but it
cannot revoke another key. If two mikao users have pasted the same key, the
end of one connection then ends the other.

## Keys at rest

Keys are encrypted with AES-256-GCM, bound to their connection's id so
that a value copied to another row does not decrypt. The encryption key
comes from a file outside the database, which `MIKAO_KEY_FILE` names
([decision](decisions/2026-12-28-key-file.md)). Each value is stored with
the id of its key.

The secrets of authenticator apps ([section 3](03-identity.md)) are
encrypted in the same way, bound to the user. What follows applies to them
as well.

The secret of an application and the verifier of an approval are encrypted in
the same way, bound to their application and to the state of the approval,
with words before it that keep one from passing for the other.

Whoever holds both the database and the key file holds every connected
account. The two must not be backed up together.

### The key file

`mikao key create` makes it, readable only by the user who runs it. Each
line has an id, a space and 32 random bytes in base64; lines that begin
with `#` are comments. The id is derived from the key, so a damaged line
is noticed. The first key is for new values, the others are for reading
older ones.

mikao refuses a file that others can read or the group can write. The
group may read it, for a server that runs as another user than the one
who made the file. `mikao serve` does not start if the file is missing,
refused, or lacks a key that a connection or an app needs. On the command line,
only what needs a key fails: a connection or user can always be deleted,
but then the keys are not revoked, which is told.

To replace the key while the server runs, for which
[the guide](../admin/README.md#replacing-the-key) has the commands:

1. `mikao key add` puts a new key first. It replaces the file, so the
   directory must be writable. A server that is running reads the file
   again before it encrypts and when it meets an unknown key.
2. `mikao key rotate` encrypts everything with it, in one transaction,
   and tells which keys are no longer used.
3. Delete the lines of those keys, after another look at `mikao key
   list`. Backups of the database from before still need them.

If a key is lost, `mikao key abandon <id>` also forgets the applications whose
secret needs it, and approvals that are not completed. mikao registers new
applications when it needs them, but cannot revoke the tokens of the old ones.
It makes the connections that
need it invalid, and their owners supply new access tokens. Users whose app
needs it still have a second login step, but only recovery codes work
([decision](decisions/2026-12-29-lost-secrets-of-apps.md)). Losing the only
key means that for every account and app.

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
  so is the size of the answer after decompression
  ([section 5](05-misskey-access.md)). Calls also have a
  limit on their total time, WebSockets do not; their client limits the
  size of messages and notices a silent peer.
- Errors have a type for each reason that a user can be told. A refused
  address is kept for the log and never shown, as it describes the
  internal network.

Some servers refuse the addresses of data centres. `MIKAO_MISSKEY_PROXY`,
or a file that `MIKAO_MISSKEY_PROXY_FILE` names, can have the URL of a
SOCKS5 proxy, which is used for the servers in `MIKAO_MISSKEY_PROXY_HOSTS`
and no others: whoever runs the proxy sees which servers are used, though
not what is said, and its failure cuts them off. mikao still resolves the
names and checks the addresses itself, as the proxy may stand in a network
with services of its own. The browsers of the users load pictures and
other media without the proxy.

The check cannot recognize internal services on public addresses, such
as the host's own. There, the server must present a valid certificate
for the name before mikao sends a request.

`MIKAO_DEV_MISSKEY_HOSTS`, a comma-separated list of `host:port`, exempts
exactly these from the HTTPS, name and address rules, for local
development instances. Browsers may then load pictures, videos and sound
from them over plain HTTP too. It is empty by default. When it is set,
`mikao serve` logs a warning with the list at every start.
