# Posting with several accounts

A new note that up to ten accounts of the user post, at once or at a
time. Each account posts one of its own. The user can save choices of
accounts.

These operations have no account in their URL, and do not look at
[`Mikao-Connection`](README.md#accounts-in-urls). Requests name each
account by the id of its connection. If one of them does not exist or
is not the user's own, nothing is done with any of them, and the error is
`other_connection`. That is also the answer if somebody else has logged
in since the page was loaded.

## What is posted

A cross post is a `post` with `targets`:

- `post` is a [Post](writing.md#post) with what all accounts have in
  common. It cannot be a reply, a quote or direct, stay on the server,
  or name files.
- `targets` is a list with an entry for each account:

| In a target  | Type           | Meaning                                  |
|--------------|----------------|------------------------------------------|
| `connection` | string         | the id of the connection                 |
| `key`        | string         | as in [Posting once](writing.md#posting-once), for this account |
| `text`       | string or null | a text for this account alone, or null for the one of `post` |
| `files`      | list of [ScheduledFile](scheduled.md#scheduledfile) | files in the drive of this account |

If the accounts are on several servers, a text that all have must not
name a user without the server, such as `@bob`: that is somebody else on
each. The same goes for the content warning and the poll.

Some servers mark a note as sensitive with all its files, and others each
file. An account of the first kind (`sensitiveNotes` in its
[Abilities](pages.md#abilities)) gets the mark if `sensitive` of the post or
of one of its files is true. For the others, the files must have been
[marked](uploads.md) in the drive, and say so here.

### What became of it

The answer has a [result](#crosspostresult) for each account, in the
order of the targets, also if some or all were refused. The status is
`200` then too. An error status says that nothing was done.

- Before the first account posts, all are checked. If one does not fit,
  it is `refused`, the others are `not_sent`, and nothing was posted now.
- Accounts that have posted with the same `key` before are not checked
  again: they are `posted`.
- After about 30 seconds, mikao answers with what is known. Accounts that
  are still being asked are `sending`. Look the outcome up then, and do
  not send the request again without the user.
- `refused` and `not_sent` may be sent again, with the same key.
  `unknown` may not, unless a person has looked and says that it was not
  posted. It takes a new key then.

## Posting

### `POST /api/v1/me/crossposts`

Posts with several accounts at once.

| Field     | Type                          | Meaning                    |
|-----------|-------------------------------|----------------------------|
| `post`    | [Post](writing.md#post)       | what they have in common   |
| `targets` | list of [targets](#what-is-posted) | the accounts          |
| `draft`   | string                        | optional: 20 to 64 letters, digits or hyphens |

Answers `200` with [CrossPostResults](#crosspostresults).

mikao remembers which notes were posted together, and
[finds them](#get-apiv1mecrosspostscopies) when one is to be deleted. Those
of several requests belong together if the user gave each the same `draft`:
send it if you may have to try again with some of the accounts.

```http
POST /api/v1/me/crossposts

{
  "draft": "0c0e5f43-7cf4-4bb5-93b8-9a5d4f1c7a01",
  "post": {
    "text": "The new release is out.", "cw": "", "visibility": "public",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": [], "poll": null
  },
  "targets": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "key": "0c0e5f43-7cf4-4bb5-93b8-9a5d4f1c7a01",
      "text": null, "files": []
    },
    {
      "connection": "01a2bfa9-ad5b-7d0e-8b38-0d5f2f8c1b77",
      "key": "7b1c2f0e-6f0f-4a37-8a39-4c9a2f6f3c02",
      "text": "New release!", "files": []
    }
  ]
}
```

```http
200 OK

{
  "results": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "outcome": "posted",
      "noteId": "n00001", "warning": "", "hints": [], "signs": [],
      "scheduled": null, "problem": null
    },
    {
      "connection": "01a2bfa9-ad5b-7d0e-8b38-0d5f2f8c1b77",
      "account": "news@another.example", "outcome": "unknown",
      "noteId": "", "warning": "", "hints": [], "signs": [], "scheduled": null,
      "problem": {
        "code": "outcome_unknown",
        "message": "The server gave no clear answer. This may have happened or not."
      }
    }
  ]
}
```

### `POST /api/v1/me/crossposts/check`

Says for each account whether it could post this now, and what its server
would show differently. Nothing is posted. It does not look at the keys,
which can be empty, nor whether the files exist: they need not be uploaded. Accounts that fit are `not_sent`.

| Field     | Type                          | Meaning                    |
|-----------|-------------------------------|----------------------------|
| `post`    | [Post](writing.md#post)       | as above                   |
| `targets` | list of [targets](#what-is-posted) | as above              |
| `at`      | time or null                  | when it is to be posted, or null for now. For a later time, a server that cannot be reached now is no problem, but files that it deletes before are |

Answers `200` with [CrossPostResults](#crosspostresults).

```http
POST /api/v1/me/crossposts/check

{
  "post": {
    "text": "Hello :blobcat:", "cw": "", "visibility": "public",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": [], "poll": null
  },
  "targets": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "key": "", "text": null, "files": []
    }
  ],
  "at": null
}
```

```http
200 OK

{
  "results": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "outcome": "not_sent",
      "noteId": "", "warning": "",
      "hints": [
        "The server has no emoji :blobcat:, so the name shows as text."
      ],
      "signs": ["1 emoji missing"],
      "scheduled": null, "problem": null
    }
  ]
}
```

### `POST /api/v1/me/crossposts/outcomes`

Tells what became of keys, from what mikao has written down. No server is
asked and nothing is posted. `not_sent` means that nothing was posted with
the key so far. As long as the request that posts has no answer, that can
still change.

| Field     | Type                          | Meaning                    |
|-----------|-------------------------------|----------------------------|
| `targets` | list of [targets](#what-is-posted) | of which only `connection` and `key` count |

Answers `200` with [CrossPostResults](#crosspostresults).

```http
POST /api/v1/me/crossposts/outcomes

{
  "targets": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "key": "0c0e5f43-7cf4-4bb5-93b8-9a5d4f1c7a01"
    }
  ]
}
```

```http
200 OK

{
  "results": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "outcome": "posted",
      "noteId": "n00001", "warning": "", "hints": [], "signs": [],
      "scheduled": null, "problem": null
    }
  ]
}
```

## Scheduling

Each account gets a [scheduled post](scheduled.md) of its own. The
scheduler sends each for itself, and the operations of
[Scheduled posts](scheduled.md) work with every one. `together` has those
that belong together.

### `POST /api/v1/me/crossposts/scheduled`

Schedules a post for each account: all of them or none. If they are all
`scheduled`, that is done. Otherwise nothing was scheduled now. The same
request again gives the posts of the first time, as they are now.

| Field     | Type                          | Meaning                    |
|-----------|-------------------------------|----------------------------|
| `at`      | time                          | as for [one account](scheduled.md#post-apiv1accountsaccountscheduled) |
| `post`    | [Post](writing.md#post)       | as above                   |
| `targets` | list of [targets](#what-is-posted) | as above              |

Answers `200` with [CrossPostResults](#crosspostresults).

Errors: `too_many_scheduled` if all of them together would be more than
200.

```http
POST /api/v1/me/crossposts/scheduled

{
  "at": "2027-01-01T12:00:00Z",
  "post": {
    "text": "Happy new year!", "cw": "", "visibility": "public",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": [], "poll": null
  },
  "targets": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "key": "d5b0a0de-54cf-4b0c-8f3c-2a0c7f0b9c03",
      "text": null, "files": []
    }
  ]
}
```

```http
200 OK

{
  "results": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "outcome": "scheduled",
      "noteId": "", "warning": "", "hints": [], "signs": [],
      "scheduled": {
        "id": "01a2bfa9-c014-7081-9ad8-6ae28270d355",
        "account": "alice@misskey.example", "state": "pending",
        "at": "2027-01-01T12:00:00Z", "version": 1,
        "post": {
          "text": "Happy new year!", "cw": "", "visibility": "public",
          "recipientIds": [], "localOnly": false, "replyId": "",
          "quoteId": "", "fileIds": [], "poll": null
        },
        "files": [], "recipients": [], "problem": null,
        "retryAt": null, "noteId": "",
        "createdAt": "2026-12-29T02:38:18.642404Z",
        "changedAt": "2026-12-29T02:38:18.642404Z",
        "ownText": false, "together": []
      },
      "problem": null
    }
  ]
}
```

### `PUT /api/v1/me/crossposts/scheduled`

Changes several scheduled posts: all of them or none. Those that are
`refused` say why; one may have been posted meanwhile. Files stay as they
are.

| Field   | Type                    | Meaning                          |
|---------|-------------------------|----------------------------------|
| `at`    | time                    | the new time of all              |
| `post`  | [Post](writing.md#post) | the new content of all, without files |
| `posts` | list                    | for each `connection`, `id`, `version` as the client has seen it, and `text` as in a [target](#what-is-posted) |

Answers `200` with [CrossPostResults](#crosspostresults). They are all
`scheduled` if they were changed.

```http
PUT /api/v1/me/crossposts/scheduled

{
  "at": "2027-01-01T13:00:00Z",
  "post": {
    "text": "Happy new year!", "cw": "", "visibility": "public",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": [], "poll": null
  },
  "posts": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "id": "01a2bfa9-c014-7081-9ad8-6ae28270d355",
      "version": 1, "text": null
    }
  ]
}
```

```http
200 OK

{
  "results": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "outcome": "refused",
      "noteId": "", "warning": "", "hints": [], "signs": [], "scheduled": null,
      "problem": {
        "code": "scheduled_posted",
        "message": "It is too late: this post was posted already."
      }
    }
  ]
}
```

### `POST /api/v1/me/crossposts/scheduled/cancel`

Cancels those of several scheduled posts that are `pending` or `failed`,
whatever the others are. It works in every state of the connections.

| Field   | Type | Meaning                                             |
|---------|------|-----------------------------------------------------|
| `posts` | list | for each `connection`, `id` and `version` as the client has seen it |

Answers `200` with [CrossPostResults](#crosspostresults). Those that were
canceled are `scheduled`, with the state `cancelled`. The others are
`refused`.

```http
POST /api/v1/me/crossposts/scheduled/cancel

{
  "posts": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "id": "01a2bfa9-c014-7081-9ad8-6ae28270d355", "version": 1
    }
  ]
}
```

```http
200 OK

{
  "results": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "outcome": "refused",
      "noteId": "", "warning": "", "hints": [], "signs": [], "scheduled": null,
      "problem": {
        "code": "scheduled_sending",
        "message": "It is too late: this post is being sent at this moment."
      }
    }
  ]
}
```

## Deleting

What one account of the user has written stands on the pages of the others
as a copy, under another id. These operations are for the original.

### `GET /api/v1/me/crossposts/copies`

Finds the original of a note that an account can read, among those that
accounts of the user have written. It is as its own server has it, which
is asked: what other servers say about a note need not be true. Show it
before you delete it.

After it come the notes of other accounts that were posted together with
it, now or at a time that was chosen. Each is read by the account that
wrote it. Those that are gone are left out. One with a `problem` could not
be read, for example because its server is down: do not delete it, as nobody
can see what that would be. mikao does not know which notes belong together
that were posted at once by a version before this operation.

| Parameter    | Meaning                                                |
|--------------|--------------------------------------------------------|
| `connection` | the id of the connection whose page shows the note     |
| `note`       | the id of the note there                               |

Answers `200` with [NoteCopies](#notecopies).

Errors: `not_own_note` if no account of the user has written it.

```http
GET /api/v1/me/crossposts/copies?connection=01a2bfa9-ad18-7c19-a46f-a513978cf6ed&note=n00009
```

```http
200 OK

{
  "items": [
    {
      "connection": "01a2bfa9-ad5b-7d0e-8b38-0d5f2f8c1b77",
      "account": "news@another.example", "id": "116754321098765432",
      "note": null, "problem": null
    }
  ]
}
```

### `POST /api/v1/me/crossposts/deletions`

Deletes up to ten notes for good, each with the account that has written
it. mikao looks first whether it has.

| Field   | Type | Meaning                                              |
|---------|------|------------------------------------------------------|
| `notes` | list | for each the `connection`, and the `id` of the note on its server |

Answers `200` with [Deletions](#deletions), also if some were not deleted.

A server can allow fewer deletions than other changes: Mastodon 30 in half
an hour. The code is `rate_limited` then. Notes that are `unknown` can be
sent again without harm.

```http
POST /api/v1/me/crossposts/deletions

{
  "notes": [
    {
      "connection": "01a2bfa9-ad5b-7d0e-8b38-0d5f2f8c1b77",
      "id": "116754321098765432"
    }
  ]
}
```

```http
200 OK

{
  "results": [
    {
      "connection": "01a2bfa9-ad5b-7d0e-8b38-0d5f2f8c1b77",
      "account": "news@another.example", "id": "116754321098765432",
      "outcome": "deleted", "problem": null
    }
  ]
}
```

## Saved choices of accounts

A user has 20 at most. They only help to choose: whoever posts names the
accounts and not the choice.

### `GET /api/v1/me/account-sets`

Answers `200` with [AccountSets](#accountsets), by their names.

```http
GET /api/v1/me/account-sets
```

```http
200 OK

{
  "items": [
    {
      "id": "01a2bfa9-d014-7081-9ad8-6ae28270d366",
      "name": "Project news",
      "accounts": [
        {
          "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
          "account": "alice@misskey.example", "state": "active"
        }
      ],
      "missing": 1
    }
  ]
}
```

### `POST /api/v1/me/account-sets`

Saves a choice.

| Field         | Type           | Meaning                             |
|---------------|----------------|-------------------------------------|
| `name`        | string         | 50 characters at most. Capitals do not make it another one |
| `connections` | list of string | the ids of up to ten connections    |

Answers `201` with the [AccountSet](#accountset).

Errors: `name_taken`, `too_many_sets`.

```http
POST /api/v1/me/account-sets

{
  "name": "Project news",
  "connections": ["01a2bfa9-ad18-7c19-a46f-a513978cf6ed"]
}
```

```http
201 Created

{
  "id": "01a2bfa9-d014-7081-9ad8-6ae28270d366",
  "name": "Project news",
  "accounts": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "state": "active"
    }
  ],
  "missing": 0
}
```

### `PUT /api/v1/me/account-sets/{id}`

Gives a choice another name and other accounts.

| Field         | Type           | Meaning                             |
|---------------|----------------|-------------------------------------|
| `name`        | string         | as above                            |
| `connections` | list of string | as above                            |

Answers `200` with the [AccountSet](#accountset).

Errors: `name_taken`.

```http
PUT /api/v1/me/account-sets/01a2bfa9-d014-7081-9ad8-6ae28270d366

{
  "name": "News",
  "connections": ["01a2bfa9-ad18-7c19-a46f-a513978cf6ed"]
}
```

```http
200 OK

{
  "id": "01a2bfa9-d014-7081-9ad8-6ae28270d366",
  "name": "News",
  "accounts": [
    {
      "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "state": "active"
    }
  ],
  "missing": 0
}
```

### `DELETE /api/v1/me/account-sets/{id}`

Deletes a choice. The accounts stay.

Answers `204`.

```http
DELETE /api/v1/me/account-sets/01a2bfa9-d014-7081-9ad8-6ae28270d366
```

```http
204 No Content
```

## Types

### CrossPostResults

| Field     | Type                                        | Meaning      |
|-----------|---------------------------------------------|--------------|
| `results` | list of [CrossPostResult](#crosspostresult) | one for each account |

### CrossPostResult

| Field        | Type            | Meaning                             |
|--------------|-----------------|-------------------------------------|
| `connection` | string          | the id of the connection            |
| `account`    | string          |                                     |
| `outcome`    | string          | One of `posted`, `scheduled`, `sending`, `unknown`, `refused` and `not_sent`, as [above](#what-became-of-it) |
| `noteId`     | string          | of a posted note, or empty          |
| `warning`    | string          | as in [Posted](writing.md#posted)   |
| `hints`      | list of string  | sentences about what the server would show in another way than its author may think |
| `signs`      | list of string  | for each of the `hints`, two or three words for where there is little room, such as `1 emoji missing` |
| `scheduled`  | [ScheduledPost](scheduled.md#scheduledpost) or null | the post that was scheduled, changed or canceled |
| `problem`    | [CrossPostProblem](#crosspostproblem) or null | why it was not done, or why that is not known |

### CrossPostProblem

| Field     | Type             | Meaning                               |
|-----------|------------------|---------------------------------------|
| `code`    | string, optional | as in an [error](README.md#errors). The command line leaves it out |
| `message` | string           | a sentence for people                 |

### NoteCopies

| Field   | Type                          | Meaning                    |
|---------|-------------------------------|----------------------------|
| `items` | list of [NoteCopy](#notecopy) | first the original of the note that was asked about, then those that were posted together with it |

### NoteCopy

| Field        | Type                       | Meaning                    |
|--------------|----------------------------|----------------------------|
| `connection` | string                     | the id of the connection whose account has written it |
| `account`    | string                     |                            |
| `id`         | string                     | of the note on the server of that account |
| `note`       | [Note](reading.md#note) or null | null if the server does not describe it in a way that can be shown |
| `problem`    | [CrossPostProblem](#crosspostproblem) or null | why it could not be read |

### Deletions

| Field     | Type                          | Meaning                  |
|-----------|-------------------------------|--------------------------|
| `results` | list of [Deletion](#deletion) | one for each note        |

### Deletion

| Field        | Type   | Meaning                                       |
|--------------|--------|-----------------------------------------------|
| `connection` | string | as in the request                             |
| `account`    | string |                                               |
| `id`         | string | as in the request                             |
| `outcome`    | string | One of `deleted`, `gone`, `unknown` and `stays`. `gone` means that it was not there any more |
| `problem`    | [CrossPostProblem](#crosspostproblem) or null | why it stays, or why that is not known |

### AccountSets

| Field   | Type                              | Meaning                |
|---------|-----------------------------------|------------------------|
| `items` | list of [AccountSet](#accountset) |                        |

### AccountSet

| Field      | Type   | Meaning                                         |
|------------|--------|-------------------------------------------------|
| `id`       | string |                                                 |
| `name`     | string |                                                 |
| `accounts` | list of [AccountSetAccount](#accountsetaccount) | the oldest first |
| `missing`  | number | how many accounts were removed since it was saved |

### AccountSetAccount

| Field        | Type   | Meaning                                       |
|--------------|--------|-----------------------------------------------|
| `connection` | string | the id of the connection                      |
| `account`    | string |                                               |
| `state`      | string | One of `disabled`, `invalid` and `active`     |
