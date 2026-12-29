# Scheduled posts

mikao itself sends these at their time. How it does so, and what becomes
of a post, is in the [design](../design/07-scheduler.md).

The list of them, as [ScheduledPosts](#scheduledposts), is only in the
[data of the page](pages.md#data) `/a/{account}/scheduled`, and one of
them in `/a/{account}/scheduled/{id}`.

Every operation on a post that exists names the `version` that the
client has seen. If the post has another one by now, the error is
`scheduled_changed`: load it again, and let the user decide again. If
its state does not allow the operation, the error says which it has,
such as `scheduled_posted`. So the same request does not count twice.
After a missing answer, look at the post before you ask again.

### `POST /api/v1/accounts/{account}/scheduled`

Schedules a post. The server is asked whether it would accept the
content now; that takes a call for the other note if it replies to one
or quotes one, and changes nothing there. If the server does not answer,
that is no error.

| Field        | Type   | Meaning                                          |
|--------------|--------|--------------------------------------------------|
| `key`        | string | of the draft, see [Posting once](writing.md#posting-once) |
| `at`         | time   | when to post it: at most 366 days ahead, and at most 5 minutes ago, which means at once |
| `post`       | [Post](writing.md#post) | the content                     |
| `files`      | list of [ScheduledFile](#scheduledfile) | describes those in `fileIds` of `post`, in the same order |
| `recipients` | list of [ScheduledRecipient](#scheduledrecipient) | likewise for `recipientIds` |

Answers `201` with a [ScheduledPost](#scheduledpost). If no answer came,
send the same request again: with the same key, content and time, it
answers the post that was scheduled, as it is now. That holds until a
week after it was posted or cancelled; see [Posting
once](writing.md#posting-once).

Errors: `too_many_scheduled`, `already_scheduled` if the draft was
scheduled with another content or time, `still_sending` and `key_used`
if it was posted or may have been, and those of [posting a
note](writing.md#post-apiv1accountsaccountnotes).

```http
POST /api/v1/accounts/alice@misskey.example/scheduled
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{
  "key": "b8a3d2e4-91a5-4c1b-8f63-7d0e5c2b9a44",
  "at": "2027-01-01T12:00:00Z",
  "post": {
    "text": "See you at the market!", "cw": "", "visibility": "home",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": ["f00001"], "poll": null
  },
  "files": [
    {
      "id": "f00001", "name": "tulips.png",
      "description": "Red tulips in a row", "sensitive": false
    }
  ],
  "recipients": []
}
```

```http
201 Created

{
  "id": "01a2bfa9-b014-7081-9ad8-6ae28270d344",
  "account": "alice@misskey.example", "state": "pending",
  "at": "2027-01-01T12:00:00Z", "version": 1,
  "post": {
    "text": "See you at the market!", "cw": "", "visibility": "home",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": ["f00001"], "poll": null
  },
  "files": [
    {
      "id": "f00001", "name": "tulips.png",
      "description": "Red tulips in a row", "sensitive": false
    }
  ],
  "recipients": [], "problem": null, "retryAt": null, "noteId": "",
  "createdAt": "2026-12-29T02:38:18.642404Z",
  "changedAt": "2026-12-29T02:38:18.642404Z",
  "ownText": false, "together": []
}
```

### `PUT /api/v1/accounts/{account}/scheduled/{id}`

Changes a post that is `pending` or `failed`. It is `pending`
afterwards. All of its content is replaced.

| Field        | Type   | Meaning                                          |
|--------------|--------|--------------------------------------------------|
| `version`    | number | that the client has seen                         |
| `at`         | time   | as above                                         |
| `post`       | [Post](writing.md#post) | as above                        |
| `files`      | list of [ScheduledFile](#scheduledfile) | as above        |
| `recipients` | list of [ScheduledRecipient](#scheduledrecipient) | as above |

Answers `200` with the [ScheduledPost](#scheduledpost).

```http
PUT /api/v1/accounts/alice@misskey.example/scheduled/01a2bfa9-b014-7081-9ad8-6ae28270d344
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{
  "version": 1, "at": "2027-01-01T15:30:00Z",
  "post": {
    "text": "See you at the market!", "cw": "", "visibility": "home",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": ["f00001"], "poll": null
  },
  "files": [
    {
      "id": "f00001", "name": "tulips.png",
      "description": "Red tulips in a row", "sensitive": false
    }
  ],
  "recipients": []
}
```

```http
200 OK

{
  "id": "01a2bfa9-b014-7081-9ad8-6ae28270d344",
  "account": "alice@misskey.example", "state": "pending",
  "at": "2027-01-01T15:30:00Z", "version": 2,
  "post": {
    "text": "See you at the market!", "cw": "", "visibility": "home",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": ["f00001"], "poll": null
  },
  "files": [
    {
      "id": "f00001", "name": "tulips.png",
      "description": "Red tulips in a row", "sensitive": false
    }
  ],
  "recipients": [], "problem": null, "retryAt": null, "noteId": "",
  "createdAt": "2026-12-29T02:38:18.642404Z",
  "changedAt": "2026-12-29T02:38:18.690368Z",
  "ownText": false, "together": []
}
```

### `DELETE /api/v1/accounts/{account}/scheduled/{id}`

Cancels a post that is `pending`, `failed` or `unknown`, and deletes its
content. It works in every state of the connection. If an `unknown` post
was posted, the note stays on the server.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `version` | that the client has seen. It must not be missing           |

Answers `200` with the [ScheduledPost](#scheduledpost).

```http
DELETE /api/v1/accounts/alice@misskey.example/scheduled/01a2bfa9-b014-7081-9ad8-6ae28270d344?version=2
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "id": "01a2bfa9-b014-7081-9ad8-6ae28270d344",
  "account": "alice@misskey.example", "state": "cancelled",
  "at": "2027-01-01T15:30:00Z", "version": 3, "post": null, "files": [],
  "recipients": [], "problem": null, "retryAt": null, "noteId": "",
  "createdAt": "2026-12-29T02:38:18.642404Z",
  "changedAt": "2026-12-29T02:38:18.715806Z",
  "ownText": false, "together": []
}
```

### `POST /api/v1/accounts/{account}/scheduled/{id}/retry`

Has a `failed` post sent now.

| Field     | Type   | Meaning                                             |
|-----------|--------|-----------------------------------------------------|
| `version` | number | that the client has seen                            |

Answers `200` with the [ScheduledPost](#scheduledpost), which is
`pending`. It is sent within seconds.

```http
POST /api/v1/accounts/alice@misskey.example/scheduled/01a2bfa9-b27b-7b70-883a-2070d52a2f1f/retry
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{"version": 2}
```

```http
200 OK

{
  "id": "01a2bfa9-b27b-7b70-883a-2070d52a2f1f",
  "account": "alice@misskey.example", "state": "pending",
  "at": "2026-12-29T02:38:24.43619Z", "version": 3,
  "post": {
    "text": "s-failed", "cw": "", "visibility": "home",
    "recipientIds": [], "localOnly": false, "replyId": "",
    "quoteId": "", "fileIds": [], "poll": null
  },
  "files": [], "recipients": [], "problem": null, "retryAt": null,
  "noteId": "", "createdAt": "2026-12-29T02:38:19.258563Z",
  "changedAt": "2026-12-29T02:38:24.435384Z",
  "ownText": false, "together": []
}
```

### `POST /api/v1/accounts/{account}/scheduled/{id}/resolve`

Says what became of an `unknown` post, after the user has looked on the
server. **If it is wrongly said that it was not posted, it is posted
twice.**

| Field     | Type    | Meaning                                            |
|-----------|---------|----------------------------------------------------|
| `version` | number  | that the client has seen                           |
| `posted`  | boolean | whether it was posted. If not, it is sent at its time, or now if that is over. It must not be missing |

Answers `200` with the [ScheduledPost](#scheduledpost). With `posted`
true it works in every state of the connection. It also confirms that
the user knows of the problem `other_audience` of a `posted` one.

```http
POST /api/v1/accounts/alice@misskey.example/scheduled/01a2bfa9-c6e4-7f33-b506-329ce1c66fe4/resolve
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{"version": 2, "posted": true}
```

```http
200 OK

{
  "id": "01a2bfa9-c6e4-7f33-b506-329ce1c66fe4",
  "account": "alice@misskey.example", "state": "posted",
  "at": "2026-12-29T02:38:24Z", "version": 3, "post": null, "files": [],
  "recipients": [], "problem": null, "retryAt": null, "noteId": "",
  "createdAt": "2026-12-29T02:38:24.468952Z",
  "changedAt": "2026-12-29T02:38:29.650494Z",
  "ownText": false, "together": []
}
```

## Types

### ScheduledPost

| Field        | Type           | Meaning                                  |
|--------------|----------------|------------------------------------------|
| `id`         | string         |                                          |
| `account`    | string         | that posts it                            |
| `state`      | string         | One of `pending`, `sending`, `posted`, `failed`, `unknown` and `cancelled`, as in the [design](../design/07-scheduler.md) |
| `at`         | time           | when to post it                          |
| `version`    | number         | changes with the content, the time and the state |
| `post`       | [Post](writing.md#post) or null | null once it was posted or cancelled |
| `files`      | list of [ScheduledFile](#scheduledfile) | empty then |
| `recipients` | list of [ScheduledRecipient](#scheduledrecipient) | empty then |
| `problem`    | [ScheduleProblem](#scheduleproblem) or null | why it was not posted, or not yet, or what is wrong with the note |
| `retryAt`    | time or null   | when it is tried again                   |
| `noteId`     | string         | the note that it became, or empty        |
| `createdAt`  | time           |                                          |
| `changedAt`  | time           | when a posted one was posted             |
| `ownText`    | boolean        | whether others, which were scheduled with it, have another text |
| `together`   | list of [ScheduledTogether](#scheduledtogether) | all that were [scheduled together](crossposts.md#scheduling), itself included. Empty if it was scheduled alone, and in answers to a change |

### ScheduledTogether

| Field        | Type    | Meaning                                       |
|--------------|---------|-----------------------------------------------|
| `id`         | string  | of the scheduled post                         |
| `connection` | string  | the id of the connection                      |
| `account`    | string  | that posts it                                 |
| `state`      | string  | One of `pending`, `sending`, `posted`, `failed`, `unknown` and `cancelled` |
| `at`         | time    | when to post it                               |
| `version`    | number  | as above                                      |
| `ownText`    | boolean | as above                                      |
| `text`       | string  | empty once it was posted or cancelled         |
| `problem`    | string  | the sentence about it, or empty               |
| `noteId`     | string  | the note that it became, or empty             |

### ScheduledFile

What to show for a file, as mikao cannot always ask the server about it.

| Field         | Type    | Meaning                          |
|---------------|---------|----------------------------------|
| `id`          | string  | has to be the one in `fileIds`   |
| `name`        | string  |                                  |
| `description` | string  | at most `descriptionLimit` characters |
| `sensitive`   | boolean |                                  |
| `keptUntil`   | time or null, optional | as the answer to the [upload](uploads.md) had it, for people. mikao does not rely on it |

### ScheduledRecipient

| Field      | Type   | Meaning                                  |
|------------|--------|------------------------------------------|
| `id`       | string | has to be the one in `recipientIds`      |
| `username` | string |                                          |
| `host`     | string | empty for a user of the account's server |

### ScheduleProblem

| Field     | Type   | Meaning                          |
|-----------|--------|----------------------------------|
| `code`    | string | for programs, such as `file_gone`, `missed` or `other_audience`. `internal/service/schedule_problems.go` has all |
| `message` | string | a sentence for people            |

### ScheduledPosts

| Field     | Type                                    | Meaning          |
|-----------|-----------------------------------------|------------------|
| `waiting` | list of [ScheduledPost](#scheduledpost) | neither posted nor cancelled, by their time. Those that have failed or are unknown are here |
| `posted`  | list of [ScheduledPost](#scheduledpost) | posted in the last week, 50 at most: those with a problem first, then the latest |
