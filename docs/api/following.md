# Following

Users are those of the account's server and of others that it knows, not
users of mikao. Operations take their id on the account's server. To
find somebody by name, load the [data of the page](pages.md#data)
`/a/{account}/users/{acct}`, which has the [Profile](#profile).

## Lists

### `GET /api/v1/accounts/{account}/users/{id}/followers`

Those who follow a user, the latest first.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `after`   | the part after this, from `next`                           |

Answers `200` with a page of [ListedUser](#listeduser). The error is
`list_hidden` if the user does not show the list to the account.

```http
GET /api/v1/accounts/alice@misskey.example/users/idbob/followers
```

```http
200 OK

{
  "items": [
    {
      "user": {
        "id": "iddave", "username": "dave", "host": "", "name": "Dave",
        "avatarUrl": "", "isBot": false, "emojis": {}
      },
      "relation": {
        "following": false, "requested": false, "followed": false,
        "requests": true, "blocking": false, "blocked": false,
        "muted": false
      }
    }
  ],
  "next": null
}
```

### `GET /api/v1/accounts/{account}/users/{id}/following`

Those whom a user follows. The rest is the same.

Answers `200` with a page of [ListedUser](#listeduser).

```http
GET /api/v1/accounts/alice@misskey.example/users/idbob/following
```

```http
200 OK

{"items": [], "next": null}
```

## Changes

The answer to these is the profile as it is after the change, since
servers do not say what following led to: the account follows the user,
or has only asked to. If the profile is null, the change was made but
could not be read.

They can be repeated: following somebody whom the account follows
already is no error, nor is ending what has ended. But while a request
waits for its answer, asking again replaces it and notifies the user
again. Misskey counts at most 100 calls an hour for following and as
many for unfollowing, also those that change nothing.

### `POST /api/v1/accounts/{account}/users/{id}/follow`

Follows a user, or asks to. The user is notified by the server.

Answers `200` with a [FollowChange](#followchange).

Errors: `blocked`, `blocking`, `server_blocked`, `user_moved`,
`follow_limit`, and `invalid` for the account itself.

```http
POST /api/v1/accounts/alice@misskey.example/users/idbob/follow
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "profile": {
    "user": {
      "id": "idbob", "username": "bob", "host": "", "name": "Bob",
      "avatarUrl": "", "isBot": false, "emojis": {}
    },
    "acct": "bob", "self": false,
    "relation": {
      "following": true, "requested": false, "followed": false,
      "requests": false, "blocking": false, "blocked": false,
      "muted": false
    },
    "description": "Writes about gardens.",
    "fields": [{"name": "Site", "value": "https://bob.example"}],
    "location": "", "birthday": "", "bannerUrl": "",
    "url": "https://misskey.example/@bob",
    "createdAt": "2026-12-01T08:00:00Z", "locked": false,
    "suspended": false, "moved": false, "movedTo": null,
    "notesCount": 0, "followersCount": 2, "followingCount": 0,
    "followRequests": false, "settingsUrl": ""
  }
}
```

### `DELETE /api/v1/accounts/{account}/users/{id}/follow`

Stops following a user.

Answers `200` with a [FollowChange](#followchange).

```http
DELETE /api/v1/accounts/alice@misskey.example/users/idbob/follow
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "profile": {
    "user": {
      "id": "idbob", "username": "bob", "host": "", "name": "Bob",
      "avatarUrl": "", "isBot": false, "emojis": {}
    },
    "acct": "bob", "self": false,
    "relation": {
      "following": false, "requested": false, "followed": false,
      "requests": false, "blocking": false, "blocked": false,
      "muted": false
    },
    "description": "Writes about gardens.",
    "fields": [{"name": "Site", "value": "https://bob.example"}],
    "location": "", "birthday": "", "bannerUrl": "",
    "url": "https://misskey.example/@bob",
    "createdAt": "2026-12-01T08:00:00Z", "locked": false,
    "suspended": false, "moved": false, "movedTo": null,
    "notesCount": 0, "followersCount": 1, "followingCount": 0,
    "followRequests": false, "settingsUrl": ""
  }
}
```

### `DELETE /api/v1/accounts/{account}/users/{id}/follow-request`

Takes back the request to follow a user. If the user has accepted it
meanwhile, the account goes on following them, which the profile tells.

Answers `200` with a [FollowChange](#followchange).

```http
DELETE /api/v1/accounts/alice@misskey.example/users/iderin/follow-request
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "profile": {
    "user": {
      "id": "iderin", "username": "erin", "host": "", "name": "Erin",
      "avatarUrl": "", "isBot": false, "emojis": {}
    },
    "acct": "erin", "self": false,
    "relation": {
      "following": false, "requested": false, "followed": false,
      "requests": true, "blocking": false, "blocked": false,
      "muted": false
    },
    "description": "", "fields": [], "location": "", "birthday": "",
    "bannerUrl": "", "url": "https://misskey.example/@erin",
    "createdAt": "2026-12-01T08:00:00Z", "locked": true,
    "suspended": false, "moved": false, "movedTo": null,
    "notesCount": 0, "followersCount": 0, "followingCount": 0,
    "followRequests": false, "settingsUrl": ""
  }
}
```

## Follow requests

### `GET /api/v1/accounts/{account}/follow-requests`

Those who ask to follow the account, the latest first.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `after`   | the part after this, from `next`                           |

Answers `200` with a page of [FollowRequest](#followrequest).

```http
GET /api/v1/accounts/alice@misskey.example/follow-requests
```

```http
200 OK

{
  "items": [
    {
      "user": {
        "id": "iderin", "username": "erin", "host": "", "name": "Erin",
        "avatarUrl": "", "isBot": false, "emojis": {}
      }
    },
    {
      "user": {
        "id": "iddave", "username": "dave", "host": "", "name": "Dave",
        "avatarUrl": "", "isBot": false, "emojis": {}
      }
    }
  ],
  "next": null
}
```

### `POST /api/v1/accounts/{account}/follow-requests/{id}/accept`

Lets a user follow the account. The id is that of the user.

Answers `204`. The error is `no_follow_request` if the user does not ask
to any more, also because it was answered before.

```http
POST /api/v1/accounts/alice@misskey.example/follow-requests/iddave/accept
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
204 No Content
```

### `POST /api/v1/accounts/{account}/follow-requests/{id}/reject`

Turns a user down.

Answers `204`. The error is the same.

```http
POST /api/v1/accounts/alice@misskey.example/follow-requests/iderin/reject
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
204 No Content
```

## Types

### Profile

| Field            | Type           | Meaning                              |
|------------------|----------------|--------------------------------------|
| `user`           | [MisskeyUser](reading.md#misskeyuser) | its `emojis` are those of all texts of the profile |
| `acct`           | string         | the name in URLs: `bob`, or `bob@host` for a user of another server |
| `self`           | boolean        | it is the account itself             |
| `relation`       | [Relation](#relation) or null | null for the account itself |
| `description`    | string         | in MFM, or plain text if there is a `content` |
| `fields`         | list of [ProfileField](#profilefield) |               |
| `location`       | string         |                                      |
| `birthday`       | string         | `YYYY-MM-DD`, or empty               |
| `bannerUrl`      | string         | may be empty                         |
| `url`            | string         | the page of the profile on its server, or empty |
| `createdAt`      | time or null   | when the user registered. For a user of another server, when the account's server first heard of them |
| `locked`         | boolean        | the user approves who follows them   |
| `suspended`      | boolean        |                                      |
| `moved`          | boolean        | the user goes on with another account |
| `movedTo`        | [MisskeyUser](reading.md#misskeyuser) or null | that account, if the server describes it |
| `notesCount`     | number         |                                      |
| `followersCount` | number or null | null if the user hides it            |
| `followingCount` | number or null | null if the user hides it            |
| `followRequests` | boolean        | somebody asks to follow the account. False for others |
| `settingsUrl`    | string         | where the account edits its profile, or empty for others |
| `content`        | list of [ContentNode](reading.md#contentnode), optional | the description as a tree, from servers that send HTML |
| `address`        | string, optional | the name by which other servers know the user, if it has another host than the server's pages |

### ProfileField

| Field        | Type                   | Meaning                          |
|--------------|------------------------|----------------------------------|
| `name`       | string                 |                                  |
| `value`      | string                 | in MFM, or plain text if there is a `content` |
| `content`    | list of [ContentNode](reading.md#contentnode) or null, optional | the value as a tree |
| `verifiedAt` | time or null, optional | when the server saw that the page behind the link names the user, too |

### Relation

| Field           | Type              | Meaning                            |
|-----------------|-------------------|------------------------------------|
| `following`     | boolean           | the account follows the user       |
| `requested`     | boolean           | the account asks to follow the user |
| `followed`      | boolean           | the user follows the account       |
| `requests`      | boolean           | the user asks to follow the account |
| `blocking`      | boolean           | the account blocks the user        |
| `blocked`       | boolean           | the user blocks the account        |
| `muted`         | boolean           | the account mutes the user         |
| `serverBlocked` | boolean, optional | the account blocks the server of the user |

### ListedUser

| Field      | Type                                  | Meaning           |
|------------|---------------------------------------|-------------------|
| `user`     | [MisskeyUser](reading.md#misskeyuser) |                   |
| `relation` | [Relation](#relation) or null         | null for the account itself |

### FollowChange

| Field     | Type                        | Meaning                        |
|-----------|-----------------------------|--------------------------------|
| `profile` | [Profile](#profile) or null | after the change, or null if it was made but could not be read |

### FollowRequest

| Field  | Type                                  | Meaning           |
|--------|---------------------------------------|-------------------|
| `user` | [MisskeyUser](reading.md#misskeyuser) | who asks          |
