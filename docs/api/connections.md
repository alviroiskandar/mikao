# Connections

A connection joins a user of mikao to an account on a server. This is
about one's own. For those of others see
[administration](admin.md#connections).

The list of one's connections is only in the [data of the
page](pages.md#data) `/settings/connections`. The data of every page has
a short form of it, as `accounts`.

## Connecting an account

The usual way is an approval on the page of the server:

1. `POST /api/v1/me/miauth` answers with the address of a page of the
   server. Send the browser there.
2. The user logs in there and approves mikao. The server sends the
   browser to `/settings/connections/miauth` with parameters in the URL.
3. Send these to `POST /api/v1/me/miauth/complete` for a Misskey server,
   if there is a `session`, or to `POST /api/v1/me/oauth/complete` for a
   Mastodon server, if there is a `state`. They are secrets until then:
   keep them out of logs.

An approval is good for 30 minutes and for one try, and only for the
user who began it. If completing it fails, or no answer comes, look at
the connections first and then begin again. If mikao has got an access
token that it cannot use, it asks the server to revoke it. If that fails
too, the `message` of the error says so.

All of these can fail because of [the settings or the
server](README.md#connecting-accounts).

### `POST /api/v1/me/connections/server`

Checks whether an account on a server can be connected, and tells what
becomes of access tokens there. It asks the server for its details,
without a token, and stores nothing.

| Field    | Type   | Meaning                                              |
|----------|--------|------------------------------------------------------|
| `server` | string | a host name, or a URL without a path                 |

Answers `200` with a [NewServer](#newserver).

```http
POST /api/v1/me/connections/server

{"server": "https://misskey.example"}
```

```http
200 OK

{"keyEnd": "revocable"}
```

#### NewServer

| Field    | Type   | Meaning                                              |
|----------|--------|------------------------------------------------------|
| `keyEnd` | string | whether mikao can revoke an access token that it does not need any more. One of `revocable`, `stays` and `unsure`. With `stays`, its user has to delete it in the settings of the server |

### `POST /api/v1/me/miauth`

Begins an approval for a new connection, on Misskey and Mastodon
servers. At a Mastodon server, mikao may register itself as an
application. A user can have ten open approvals for each kind of server;
another one replaces the oldest.

| Field    | Type   | Meaning                                              |
|----------|--------|------------------------------------------------------|
| `server` | string | a host name, or a URL without a path                 |

Answers `200` with a [MiAuthPage](#miauthpage).

```http
POST /api/v1/me/miauth

{"server": "https://misskey.example"}
```

```http
200 OK

{
  "url": "https://misskey.example/miauth/bc00b0c2-293e-4e3b-abde-0513c2091a74?callback=https%3A%2F%2Fmikao.example%2Fsettings%2Fconnections%2Fmiauth&name=mikao&permission=read%3Aaccount%2Cread%3Afollowing%2Cread%3Anotifications%2Cwrite%3Adrive%2Cwrite%3Afollowing%2Cwrite%3Anotes%2Cwrite%3Anotifications%2Cwrite%3Areactions%2Cwrite%3Avotes"
}
```

#### MiAuthPage

| Field | Type   | Meaning                                                 |
|-------|--------|---------------------------------------------------------|
| `url` | string | the page of the server on which its user approves mikao |

### `POST /api/v1/me/miauth/complete`

Completes an approval on a Misskey server. mikao collects the access
token, which the server gives out only once. It connects the account, or
gives the connection for which the approval was begun the new token.

| Field     | Type   | Meaning                                             |
|-----------|--------|-----------------------------------------------------|
| `session` | string | the parameter of this name in the URL               |

Answers `200` with a [ReplacedKey](#replacedkey), also for a new
connection.

Errors: `miauth_ended`, `not_approved`, `already_connected`,
`other_account`.

```http
POST /api/v1/me/miauth/complete

{"session": "..."}
```

```http
200 OK

{
  "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
  "owner": {"id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice"},
  "software": "misskey", "account": "alice@misskey.example",
  "server": "https://misskey.example", "host": "misskey.example",
  "userId": "idalice", "username": "alice", "displayName": "",
  "avatarUrl": "", "state": "active", "disabledBy": null,
  "permissions": {
    "granted": [
      "read:account", "read:following", "read:notifications",
      "write:drive", "write:following", "write:notes",
      "write:notifications", "write:reactions", "write:votes"
    ],
    "missing": [], "unknown": []
  },
  "createdAt": "2026-12-29T02:38:17.880923Z",
  "checkedAt": "2026-12-29T02:38:17.880923Z", "oldKeyRevoked": true
}
```

### `POST /api/v1/me/oauth/complete`

The same for a Mastodon server.

| Field   | Type   | Meaning                                               |
|---------|--------|-------------------------------------------------------|
| `app`   | string | the parameter of this name in the URL                 |
| `state` | string | likewise                                              |
| `code`  | string | likewise                                              |

Answers `200` with a [ReplacedKey](#replacedkey). The errors are the
same.

The answer looks like the one above. This is what a `state` leads to
that was used before:

```http
POST /api/v1/me/oauth/complete

{"app": "...", "state": "...", "code": "..."}
```

```http
409 Conflict

{
  "error": {
    "code": "miauth_ended",
    "message": "This approval is not valid any more, or another user of mikao asked for it. Please begin again."
  }
}
```

### `POST /api/v1/me/connections`

Connects an account with an access token that its user has made in the
settings of a Misskey server. It does not work for Mastodon servers. The
token is checked with calls that change nothing.

| Field    | Type   | Meaning                                              |
|----------|--------|------------------------------------------------------|
| `server` | string | a host name, or a URL without a path                 |
| `key`    | string | the access token. It gives access to the account     |

Answers `201` with a [Connection](#connection).

Errors: `already_connected`, and `invalid` if the server refuses the
token or if it lacks the permission `read:account`. After a missing
answer, the same request is safe: it connects the account, or says that
it is connected.

```http
POST /api/v1/me/connections

{"server": "https://misskey.example", "key": "..."}
```

```http
201 Created

{
  "id": "01a2bfa9-b07e-7775-b6ea-9acc69707820",
  "owner": {"id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice"},
  "software": "misskey", "account": "dave@misskey.example",
  "server": "https://misskey.example", "host": "misskey.example",
  "userId": "iddave", "username": "dave", "displayName": "",
  "avatarUrl": "", "state": "active", "disabledBy": null,
  "permissions": {
    "granted": ["read:account", "read:notifications", "write:notes"],
    "missing": [
      "read:following", "write:drive", "write:following",
      "write:notifications", "write:reactions", "write:votes"
    ],
    "unknown": []
  },
  "createdAt": "2026-12-29T02:38:18.751635Z",
  "checkedAt": "2026-12-29T02:38:18.751635Z"
}
```

## One connection

These work in every state of the connection, unless they say otherwise.
None of them ever shows the access token.

### `GET /api/v1/accounts/{account}`

Answers `200` with the [Connection](#connection). It asks no server, so
it is a cheap way to find out whether the session and the connection are
still good.

```http
GET /api/v1/accounts/alice@misskey.example
```

```http
200 OK

{
  "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
  "owner": {"id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice"},
  "software": "misskey", "account": "alice@misskey.example",
  "server": "https://misskey.example", "host": "misskey.example",
  "userId": "idalice", "username": "alice", "displayName": "",
  "avatarUrl": "", "state": "active", "disabledBy": null,
  "permissions": {
    "granted": [
      "read:account", "read:following", "read:notifications",
      "write:drive", "write:following", "write:notes",
      "write:notifications", "write:reactions", "write:votes"
    ],
    "missing": [], "unknown": []
  },
  "createdAt": "2026-12-29T02:38:17.880923Z",
  "checkedAt": "2026-12-29T02:38:17.880923Z"
}
```

### `POST /api/v1/accounts/{account}/check`

Asks the server about the account and what the access token allows, and
stores the answer. If the token does not work, that is no error: the
connection then has the state `invalid`. One that was `invalid` becomes
`active` if its token works again. That takes nine calls to a Misskey
server.

Answers `200` with the [Connection](#connection). A connection that is
disabled is not checked.

```http
POST /api/v1/accounts/alice@misskey.example/check
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
  "owner": {"id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice"},
  "software": "misskey", "account": "alice@misskey.example",
  "server": "https://misskey.example", "host": "misskey.example",
  "userId": "idalice", "username": "alice", "displayName": "",
  "avatarUrl": "", "state": "active", "disabledBy": null,
  "permissions": {
    "granted": [
      "read:account", "read:following", "read:notifications",
      "write:drive", "write:following", "write:notes",
      "write:notifications", "write:reactions", "write:votes"
    ],
    "missing": [], "unknown": []
  },
  "createdAt": "2026-12-29T02:38:17.880923Z",
  "checkedAt": "2026-12-29T02:38:17.986667Z"
}
```

### `POST /api/v1/accounts/{account}/disable`

Keeps mikao from using the connection. Its streams end. Its scheduled
posts wait for up to an hour after their time, and then fail. The access
token stays valid.

Answers `200` with the [Connection](#connection), also if it was
disabled.

```http
POST /api/v1/accounts/alice@misskey.example/disable
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
  "owner": {"id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice"},
  "software": "misskey", "account": "alice@misskey.example",
  "server": "https://misskey.example", "host": "misskey.example",
  "userId": "idalice", "username": "alice", "displayName": "",
  "avatarUrl": "", "state": "disabled", "disabledBy": "owner",
  "permissions": {
    "granted": [
      "read:account", "read:following", "read:notifications",
      "write:drive", "write:following", "write:notes",
      "write:notifications", "write:reactions", "write:votes"
    ],
    "missing": [], "unknown": []
  },
  "createdAt": "2026-12-29T02:38:17.880923Z",
  "checkedAt": "2026-12-29T02:38:17.986667Z"
}
```

### `POST /api/v1/accounts/{account}/enable`

Reverses that. What an administrator has disabled only an administrator
can enable: the error is `disabled_by_administrator`.

Answers `200` with the [Connection](#connection), also if it was
enabled.

```http
POST /api/v1/accounts/alice@misskey.example/enable
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
  "owner": {"id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice"},
  "software": "misskey", "account": "alice@misskey.example",
  "server": "https://misskey.example", "host": "misskey.example",
  "userId": "idalice", "username": "alice", "displayName": "",
  "avatarUrl": "", "state": "active", "disabledBy": null,
  "permissions": {
    "granted": [
      "read:account", "read:following", "read:notifications",
      "write:drive", "write:following", "write:notes",
      "write:notifications", "write:reactions", "write:votes"
    ],
    "missing": [], "unknown": []
  },
  "createdAt": "2026-12-29T02:38:17.880923Z",
  "checkedAt": "2026-12-29T02:38:17.986667Z"
}
```

### `POST /api/v1/accounts/{account}/miauth`

Begins an approval that gives the connection a new access token. It goes
on like [connecting an account](#connecting-an-account).

Answers `200` with a [MiAuthPage](#miauthpage). It is refused if an
administrator has disabled the connection.

```http
POST /api/v1/accounts/alice@misskey.example/miauth
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "url": "https://misskey.example/miauth/6311b2f4-417f-487d-88dc-0b43b3a86ecb?callback=https%3A%2F%2Fmikao.example%2Fsettings%2Fconnections%2Fmiauth&name=mikao&permission=read%3Aaccount%2Cread%3Afollowing%2Cread%3Anotifications%2Cwrite%3Adrive%2Cwrite%3Afollowing%2Cwrite%3Anotes%2Cwrite%3Anotifications%2Cwrite%3Areactions%2Cwrite%3Avotes"
}
```

### `PUT /api/v1/accounts/{account}/key`

Gives the connection another access token for the same account, on a
Misskey server. The one that it had is revoked on the server. A
connection that its owner has disabled stays so.

| Field | Type   | Meaning                                                 |
|-------|--------|---------------------------------------------------------|
| `key` | string | the new access token                                    |

Answers `200` with a [ReplacedKey](#replacedkey).

Errors: `other_account`, and `invalid` as for `POST
/api/v1/me/connections`. The same request can be sent again without
harm.

```http
PUT /api/v1/accounts/alice@misskey.example/key
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{"key": "..."}
```

```http
200 OK

{
  "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
  "owner": {"id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice"},
  "software": "misskey", "account": "alice@misskey.example",
  "server": "https://misskey.example", "host": "misskey.example",
  "userId": "idalice", "username": "alice", "displayName": "",
  "avatarUrl": "", "state": "active", "disabledBy": null,
  "permissions": {
    "granted": ["read:account"],
    "missing": [
      "read:following", "read:notifications", "write:drive",
      "write:following", "write:notes", "write:notifications",
      "write:reactions", "write:votes"
    ],
    "unknown": []
  },
  "createdAt": "2026-12-29T02:38:17.880923Z",
  "checkedAt": "2026-12-29T02:38:18.149323Z", "oldKeyRevoked": true
}
```

### `DELETE /api/v1/accounts/{account}`

Removes the connection with its scheduled posts, and asks the server to
revoke the access token. The connection is removed even if that fails.
Notes and files on the server stay.

Answers `200` with a [RemovedConnection](#removedconnection). It is
refused if an administrator has disabled the connection. If no answer
came, a second request answers 404 once the connection is gone.

```http
DELETE /api/v1/accounts/dave@misskey.example
Mikao-Connection: 01a2bfa9-b07e-7775-b6ea-9acc69707820
```

```http
200 OK

{
  "id": "01a2bfa9-b07e-7775-b6ea-9acc69707820",
  "owner": {"id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice"},
  "software": "misskey", "account": "dave@misskey.example",
  "server": "https://misskey.example", "host": "misskey.example",
  "userId": "iddave", "username": "dave", "displayName": "",
  "avatarUrl": "", "state": "active", "disabledBy": null,
  "permissions": {
    "granted": ["read:account", "read:notifications", "write:notes"],
    "missing": [
      "read:following", "write:drive", "write:following",
      "write:notifications", "write:reactions", "write:votes"
    ],
    "unknown": []
  },
  "createdAt": "2026-12-29T02:38:18.751635Z",
  "checkedAt": "2026-12-29T02:38:18.751635Z", "keyRevoked": true
}
```

## Types

### Connection

| Field         | Type           | Meaning                                 |
|---------------|----------------|-----------------------------------------|
| `id`          | string         | of the connection, for the header [`Mikao-Connection`](README.md#accounts-in-urls) |
| `owner`       | [Owner](#owner) | the user of mikao                      |
| `software`    | string         | what the server runs. One of `misskey` and `mastodon`. Forks of Misskey count as `misskey` |
| `account`     | string         | `<user>@<host>`, as in URLs             |
| `server`      | string         | URL of the server                       |
| `host`        | string         | of the server                           |
| `userId`      | string         | of the account on the server            |
| `username`    | string         | of the account on the server            |
| `displayName` | string         | empty if it has none                    |
| `avatarUrl`   | string         | empty if it has none                    |
| `state`       | string         | One of `active`, `disabled` and `invalid`. The last means that the server refuses the access token |
| `disabledBy`  | string or null | who has disabled it. One of `owner` and `administrator` |
| `permissions` | [Permissions](#permissions) | of the access token        |
| `createdAt`   | time           |                                         |
| `checkedAt`   | time           | when the server last described the account and the permissions |

### Owner

| Field  | Type   | Meaning        |
|--------|--------|----------------|
| `id`   | string | of the user    |
| `name` | string | of the user    |

### Permissions

Those that mikao uses, by the names of Misskey: `read:account`,
`read:following`, `read:notifications`, `write:drive`,
`write:following`, `write:notes`, `write:notifications`,
`write:reactions` and `write:votes`.

| Field     | Type           | Meaning                                     |
|-----------|----------------|---------------------------------------------|
| `granted` | list of string | the token has them                          |
| `missing` | list of string | it lacks them                               |
| `unknown` | list of string | the server did not tell                     |

### ReplacedKey

A [Connection](#connection) with one more field:

| Field           | Type    | Meaning                                      |
|-----------------|---------|----------------------------------------------|
| `oldKeyRevoked` | boolean | false if the access token that it had may still be valid. For a new connection it is true |

### RemovedConnection

A [Connection](#connection) as it was, with one more field:

| Field        | Type    | Meaning                                         |
|--------------|---------|-------------------------------------------------|
| `keyRevoked` | boolean | false if its access token may still be valid. Its user can revoke it on the server |
