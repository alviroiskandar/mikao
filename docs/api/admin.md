# Administration

What needs a role. The [design](../design/03-identity.md#roles) says
what each role may do. In short: an `admin` manages users with the role
`user`, and their connections. A `superadmin` manages everybody, and
alone changes roles and settings and reads the audit log.

- A user whom one may not manage is `not_found`, the same as one that
  does not exist. `not_allowed` is said where it is about no user, or
  about one whom the caller can see, such as themselves.
- Everything that changes something here is recorded in the audit log.

## Users

### `GET /api/v1/admin/users`

The users whom the caller may manage, by name. For admins and
superadmins.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `after`   | the part after this, from `next`                           |
| `limit`   | how many, from 1 to 200. 50 without it                     |

Answers `200` with a page of [User](#user).

```http
GET /api/v1/admin/users?limit=2
```

```http
200 OK

{
  "items": [
    {
      "id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice",
      "role": "user", "disabled": false,
      "createdAt": "2026-12-29T02:38:17.023648Z", "totp": false
    },
    {
      "id": "01a2bfa9-a4b3-7bcf-a0a8-dd29cc1b6ed5", "name": "carol",
      "role": "superadmin", "disabled": false,
      "createdAt": "2026-12-29T02:38:15.707003Z", "totp": false
    }
  ],
  "next": "carol"
}
```

### `POST /api/v1/admin/users`

Creates a user, with a password that mikao makes up. For admins and
superadmins. An admin can only create the role `user`.

| Field  | Type   | Meaning                                                |
|--------|--------|--------------------------------------------------------|
| `name` | string | 1 to 32 ASCII letters, digits, dots, hyphens and underscores, beginning with a letter or digit |
| `role` | string | `user`, `admin` or `superadmin`                        |

Answers `201` with a [UserWithPassword](#userwithpassword). The password
is only in this answer. If no answer came, the user may exist all the
same: the same request says `name_taken` then, and [another
password](#post-apiv1adminusersidreset-password) solves it.

```http
POST /api/v1/admin/users

{"name": "alice", "role": "user"}
```

```http
201 Created

{
  "id": "01a2bfa9-a9da-7320-b001-b8a291a7dd28", "name": "alice",
  "role": "user", "disabled": false,
  "createdAt": "2026-12-29T02:38:17.023648Z", "totp": false,
  "password": "FKXVWWOWEZMAWMVIMPGFMLRRXH"
}
```

### `GET /api/v1/admin/users/{id}`

One user: somebody whom the caller may manage, or themselves. The latter
works for every role.

Answers `200` with a [User](#user).

```http
GET /api/v1/admin/users/01a2bfa9-dd03-749a-9b03-82d0bd174a07
```

```http
200 OK

{
  "id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "frank",
  "role": "user", "disabled": false,
  "createdAt": "2026-12-29T02:38:30.142327Z", "totp": false
}
```

### `DELETE /api/v1/admin/users/{id}`

Deletes a user for good, with all connections and scheduled posts. Then
mikao asks the servers to revoke the access tokens. For admins and
superadmins; superadmins can delete themselves.

Answers `204`, or `200` with [UnrevokedAccounts](#unrevokedaccounts) if
some tokens may still be valid. The error is `last_superadmin` for the
last one that is enabled.

```http
DELETE /api/v1/admin/users/01a2bfa9-dd03-749a-9b03-82d0bd174a07
```

```http
204 No Content
```

This is the answer if a server does not revoke a token:

```http
DELETE /api/v1/admin/users/01a2bfa9-e5ce-746e-a7ab-065c7d0f342c
```

```http
200 OK

{"unrevokedAccounts": ["dave@misskey.example"]}
```

#### UnrevokedAccounts

| Field               | Type           | Meaning                           |
|---------------------|----------------|-----------------------------------|
| `unrevokedAccounts` | list of string | accounts whose access token may still be valid. Their user has to revoke it on the server. mikao cannot tell this again later |

### `PUT /api/v1/admin/users/{id}/name`

Renames a user, who logs in with the new name from then on. Sessions
stay. For admins and superadmins.

| Field  | Type   | Meaning                                                |
|--------|--------|--------------------------------------------------------|
| `name` | string | as for a new user                                      |

Answers `200` with the [User](#user). The error is `name_taken`.

```http
PUT /api/v1/admin/users/01a2bfa9-dd03-749a-9b03-82d0bd174a07/name

{"name": "francis"}
```

```http
200 OK

{
  "id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "francis",
  "role": "user", "disabled": false,
  "createdAt": "2026-12-29T02:38:30.142327Z", "totp": false
}
```

### `PUT /api/v1/admin/users/{id}/role`

Gives a user another role, and ends their sessions. Only for
superadmins. Whoever becomes a superadmin can take over the whole
installation.

| Field  | Type   | Meaning                                                |
|--------|--------|--------------------------------------------------------|
| `role` | string | `user`, `admin` or `superadmin`                        |

Answers `200` with the [User](#user). The error is `last_superadmin` for
the last one that is enabled.

```http
PUT /api/v1/admin/users/01a2bfa9-dd03-749a-9b03-82d0bd174a07/role

{"role": "admin"}
```

```http
200 OK

{
  "id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "francis",
  "role": "admin", "disabled": false,
  "createdAt": "2026-12-29T02:38:30.142327Z", "totp": false
}
```

### `POST /api/v1/admin/users/{id}/disable`

Keeps a user from logging in, and ends their sessions. Their scheduled
posts wait for up to an hour after their time, and then fail. For admins
and superadmins.

Answers `200` with the [User](#user), also if the user was disabled. The
error is `last_superadmin` for the last one that is enabled.

```http
POST /api/v1/admin/users/01a2bfa9-dd03-749a-9b03-82d0bd174a07/disable
```

```http
200 OK

{
  "id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "francis",
  "role": "admin", "disabled": true,
  "createdAt": "2026-12-29T02:38:30.142327Z", "totp": false
}
```

### `POST /api/v1/admin/users/{id}/enable`

Reverses that. The sessions stay ended. For admins and superadmins.

Answers `200` with the [User](#user), also if the user was enabled.

```http
POST /api/v1/admin/users/01a2bfa9-dd03-749a-9b03-82d0bd174a07/enable
```

```http
200 OK

{
  "id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "francis",
  "role": "admin", "disabled": false,
  "createdAt": "2026-12-29T02:38:30.142327Z", "totp": false
}
```

### `POST /api/v1/admin/users/{id}/reset-password`

Gives a user another password, which mikao makes up, and ends their
sessions. The second login step stays on. For admins and superadmins,
but not for themselves: the error is `not_allowed`.

Answers `200` with a [UserWithPassword](#userwithpassword). The password
is only in this answer. If none came, ask again, which makes another
one.

```http
POST /api/v1/admin/users/01a2bfa9-dd03-749a-9b03-82d0bd174a07/reset-password
```

```http
200 OK

{
  "id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "francis",
  "role": "admin", "disabled": false,
  "createdAt": "2026-12-29T02:38:30.142327Z", "totp": false,
  "password": "EQSN5IFOETMU2KVFGM2EOL6MMF"
}
```

### `POST /api/v1/admin/users/{id}/disable-totp`

Turns off the second login step of a user who has lost the app and the
recovery codes, and ends their sessions. For admins and superadmins, but
not for themselves: the error is `not_allowed`.

Answers `200` with the [User](#user), also if the step was off.

```http
POST /api/v1/admin/users/01a2bfa9-dd03-749a-9b03-82d0bd174a07/disable-totp
```

```http
200 OK

{
  "id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "francis",
  "role": "admin", "disabled": false,
  "createdAt": "2026-12-29T02:38:30.142327Z", "totp": false
}
```

## Connections

Administrators see that a connection exists and its state. They cannot
use it. The list is only in the [data of the page](pages.md#data)
`/admin/connections`.

The id is that of the [connection](connections.md#connection), as two
users can have connected the same account. The caller's own connections
are `not_found` here: for these, they are the owner.

### `POST /api/v1/admin/connections/{id}/disable`

Keeps the connection from being used, until an administrator enables it
again. For those who may manage its owner.

Answers `204`, also if it was disabled.

```http
POST /api/v1/admin/connections/01a2bfa9-ad18-7c19-a46f-a513978cf6ed/disable
```

```http
204 No Content
```

### `POST /api/v1/admin/connections/{id}/enable`

Reverses that. For those who may manage its owner. What the owner has
disabled only the owner can enable: the error is `not_allowed`.

Answers `204`, also if it was enabled.

```http
POST /api/v1/admin/connections/01a2bfa9-ad18-7c19-a46f-a513978cf6ed/enable
```

```http
204 No Content
```

### `DELETE /api/v1/admin/connections/{id}`

Removes a connection with its scheduled posts, and asks the server to
revoke the access token. The connection is removed even if that fails.
For those who may manage its owner.

Answers `200` with a
[RemovedManagedConnection](#removedmanagedconnection).

```http
DELETE /api/v1/admin/connections/01a2bfa9-e325-7844-aa00-f015f8879c31
```

```http
200 OK

{
  "account": "dave@misskey.example", "server": "https://misskey.example",
  "keyRevoked": true
}
```

#### RemovedManagedConnection

| Field        | Type    | Meaning                                         |
|--------------|---------|-------------------------------------------------|
| `account`    | string  | `<user>@<host>`                                 |
| `server`     | string  | URL of the server                               |
| `keyRevoked` | boolean | false if the access token may still be valid. Its user has to revoke it on the server |

## Audit log

### `GET /api/v1/admin/audit`

What was done, the newest first. Only for superadmins. The entries have
names and addresses of users, but no passwords, tokens or notes.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `after`   | the part after this, from `next`                           |
| `limit`   | how many, from 1 to 200. 50 without it                     |

Answers `200` with a page of [AuditEntry](#auditentry).

```http
GET /api/v1/admin/audit?limit=2
```

```http
200 OK

{
  "items": [
    {
      "id": "01a2bfa9-df82-7cb6-af2d-f44062315511",
      "at": "2026-12-29T02:38:30.790358Z",
      "actor": {
        "kind": "user", "id": "01a2bfa9-a4b3-7bcf-a0a8-dd29cc1b6ed5",
        "name": "carol"
      },
      "action": "user.delete",
      "subject": {"id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "francis"},
      "details": {"role": "admin"}
    },
    {
      "id": "01a2bfa9-df66-741a-b29e-b230ee8d6573",
      "at": "2026-12-29T02:38:30.758347Z",
      "actor": {
        "kind": "user", "id": "01a2bfa9-a4b3-7bcf-a0a8-dd29cc1b6ed5",
        "name": "carol"
      },
      "action": "user.reset_password",
      "subject": {"id": "01a2bfa9-dd03-749a-9b03-82d0bd174a07", "name": "francis"},
      "details": {}
    }
  ],
  "next": "01a2bfa9-df66-741a-b29e-b230ee8d6573"
}
```

## Settings

The settings with their values, titles and descriptions are only in the
[data of the page](pages.md#data) `/admin/settings`.

### `PUT /api/v1/admin/settings/{name}`

Changes a system setting. Only for superadmins. It applies at once.

| Field   | Type   | Meaning                                               |
|---------|--------|-------------------------------------------------------|
| `value` | string | the new value, always as text: `true` or `false` for a `switch`, digits for a `number`, and for `servers` their URLs with spaces between them, or `any` |
| `seen`  | string | the value that the client has seen. It must not be missing |

Answers `204`, also if the setting has this value already, whatever was
`seen`.

Errors: `setting_changed` if it has neither this value nor the one that
was `seen`, `not_found` for an unknown name, and `invalid` for the
value.

```http
PUT /api/v1/admin/settings/connections-per-user

{"value": "10", "seen": "20"}
```

```http
204 No Content
```

## Types

### User

A user of mikao.

| Field       | Type    | Meaning                                          |
|-------------|---------|--------------------------------------------------|
| `id`        | string  |                                                  |
| `name`      | string  |                                                  |
| `role`      | string  | One of `user`, `admin` and `superadmin`          |
| `disabled`  | boolean | the user cannot log in                           |
| `createdAt` | time    |                                                  |
| `totp`      | boolean | the second login step is on                      |

### UserWithPassword

A [User](#user) with one more field:

| Field      | Type             | Meaning                                  |
|------------|------------------|------------------------------------------|
| `password` | string, optional | the one that mikao has made up. It is stored nowhere, so pass it on safely |

### AuditEntry

| Field     | Type                | Meaning                                  |
|-----------|---------------------|------------------------------------------|
| `id`      | string              |                                          |
| `at`      | time                |                                          |
| `actor`   | [Actor](#actor)     | who did it                               |
| `action`  | string              | such as `user.create`. The part before the dot is what the subject is: `user`, `connection`, `setting` or another one |
| `subject` | [Subject](#subject) | to whom or what                          |
| `details` | map of string       | depends on the action                    |

### Actor

| Field  | Type           | Meaning                                         |
|--------|----------------|-------------------------------------------------|
| `kind` | string         | `user`, or `command_line`                       |
| `id`   | string or null | null unless it was a user                       |
| `name` | string         | as it was then. For the command line, the user of the operating system |

### Subject

| Field  | Type           | Meaning                                         |
|--------|----------------|-------------------------------------------------|
| `id`   | string or null | null for something without an id                |
| `name` | string         | as it was then                                  |
