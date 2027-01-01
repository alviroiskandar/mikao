# Reading notes

All of these answer notes as the account sees them, and change nothing
on the server. What each costs is in the
[design](../design/05-misskey-access.md#what-a-look-costs); on a Misskey
server it is one call, unless it says otherwise here.

A note with what it replies to and its replies, a [Thread](#thread), is
only in the [data of the page](pages.md#data) `/a/{account}/notes/{id}`.

## Timelines

### `GET /api/v1/accounts/{account}/timelines/home`

The notes of those whom the account follows.

### `GET /api/v1/accounts/{account}/timelines/local`

The public notes of the server.

### `GET /api/v1/accounts/{account}/timelines/social`

Both together. Mastodon servers have none: `no_timeline`.

### `GET /api/v1/accounts/{account}/timelines/global`

The public notes of all servers that the server knows.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `until`   | the notes before the one with this id                      |
| `since`   | the notes directly after the one with this id              |

Without a parameter, it is the newest part. This holds for all four
timelines.

Answers `200` with a [NotePage](#notepage).

With `since` it can take a second call. If there are many notes in
between, some replies can be missing.

The error is `timeline_off` if the server has turned a timeline off.

```http
GET /api/v1/accounts/alice@misskey.example/timelines/global
```

```http
200 OK

{
  "items": [
    {
      "id": "n00002", "createdAt": "2026-12-29T02:37:18.271485154Z",
      "author": {
        "id": "iderin", "username": "erin", "host": "",
        "name": "The erin",
        "avatarUrl": "https://misskey.example/media/avatar.svg",
        "isBot": false, "emojis": {}
      },
      "hidden": false, "visibility": "public", "localOnly": false,
      "channel": "", "url": "https://misskey.example/notes/n00002",
      "cw": null, "text": "Which one next?", "emojis": {}, "files": [],
      "hasPoll": true,
      "poll": {
        "multiple": false, "expiresAt": null,
        "choices": [
          {"text": "Roses", "votes": 3, "mine": false},
          {"text": "Peonies", "votes": 1, "mine": false}
        ]
      },
      "reply": null, "renote": null, "repliesCount": 0,
      "renotesCount": 0, "reactions": [], "accepts": "all"
    },
    {
      "id": "n00001", "createdAt": "2026-12-29T02:36:18.271491414Z",
      "author": {
        "id": "idbob", "username": "bob", "host": "", "name": "The bob",
        "avatarUrl": "https://misskey.example/media/avatar.svg",
        "isBot": false, "emojis": {}
      },
      "hidden": false, "visibility": "public", "localOnly": false,
      "channel": "", "url": "https://misskey.example/notes/n00001",
      "cw": null, "text": "The tulips are out! :tulip:",
      "emojis": {"tulip": "https://misskey.example/media/avatar.svg"},
      "files": [], "hasPoll": false, "poll": null, "reply": null,
      "renote": null, "repliesCount": 0, "renotesCount": 0,
      "reactions": [
        {
          "reaction": ":tulip@.:",
          "url": "https://misskey.example/media/avatar.svg",
          "count": 2, "mine": false,
          "usable": true
        }
      ],
      "accepts": "all"
    }
  ],
  "next": "n00001", "newer": "n00002"
}
```

## Replies to a note

### `GET /api/v1/accounts/{account}/notes/{id}/replies`

The replies to a note and the quotes of it, the oldest first, without
the replies to these. For a Mastodon server mikao has to read the whole
thread each time.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `after`   | the replies after this one, from `next`                    |

Answers `200` with [Replies](#replies).

```http
GET /api/v1/accounts/alice@misskey.example/notes/n00001/replies
```

```http
200 OK

{
  "items": [
    {
      "note": {
        "id": "n00003", "createdAt": "2026-12-29T02:36:18.460076169Z",
        "author": {
          "id": "idalice", "username": "alice", "host": "",
          "name": "The alice",
          "avatarUrl": "https://misskey.example/media/avatar.svg",
          "isBot": false, "emojis": {}
        },
        "hidden": false, "visibility": "public", "localOnly": false,
        "channel": "", "url": "https://misskey.example/notes/n00003",
        "cw": null, "text": "Mine come next week.", "emojis": {},
        "files": [], "hasPoll": false, "poll": null,
        "reply": {
          "id": "n00001", "deleted": false,
          "note": {
            "id": "n00001",
            "createdAt": "2026-12-29T02:34:18.46008312Z",
            "author": {
              "id": "idbob", "username": "bob", "host": "",
              "name": "The bob",
              "avatarUrl": "https://misskey.example/media/avatar.svg",
              "isBot": false, "emojis": {}
            },
            "hidden": false, "visibility": "public", "localOnly": false,
            "channel": "", "url": "https://misskey.example/notes/n00001",
            "cw": null, "text": "The tulips are out! :tulip:",
            "emojis": {"tulip": "https://misskey.example/media/avatar.svg"},
            "files": [], "hasPoll": false, "poll": null, "reply": null,
            "renote": null, "repliesCount": 1, "renotesCount": 1,
            "reactions": [
              {
                "reaction": ":tulip@.:",
                "url": "https://misskey.example/media/avatar.svg",
                "count": 2, "mine": false,
                "usable": true
              }
            ],
            "accepts": "all"
          }
        },
        "renote": null, "repliesCount": 0, "renotesCount": 0,
        "reactions": [], "accepts": "all"
      },
      "replies": null
    }
  ],
  "next": null
}
```

## Reactions to a note

### `GET /api/v1/accounts/{account}/notes/{id}/reactions`

Who reacted to a note, the latest first, 30 at once.

| Parameter  | Meaning                                                   |
|------------|-----------------------------------------------------------|
| `reaction` | only those with this one, as the note names it            |
| `after`    | what `next` of the part before says                       |

Answers `200` with a page of [UserReaction](#userreaction). There can be
fewer users than the note counts: a server names only those whom it knows,
and some leave out whom the account mutes or blocks.

```http
GET /api/v1/accounts/alice@misskey.example/notes/n00001/reactions?reaction=:tulip@.:
```

```http
200 OK

{
  "items": [
    {
      "id": "r00002",
      "user": {
        "id": "idbob", "username": "bob", "host": "", "name": "The bob",
        "avatarUrl": "https://misskey.example/media/avatar.svg",
        "isBot": false, "emojis": {}
      },
      "reaction": ":tulip@.:"
    }
  ],
  "next": null
}
```

## Popular hashtags

### `GET /api/v1/accounts/{account}/hashtags`

Up to 10 hashtags that many use at the time on the account's server, the most
popular first. It chooses them, and there can be none. The answer can be 5
minutes old.

Answers `200` with [Hashtags](#hashtags).

```http
GET /api/v1/accounts/alice@misskey.example/hashtags
```

```http
200 OK

{
  "items": [
    { "name": "caturday", "users": 12 }
  ]
}
```

## Notes with a hashtag

### `GET /api/v1/accounts/{account}/hashtags/{hashtag}/notes`

The notes with a hashtag that the account's server knows, the newest first. The
name is that of a [Hashtag](#hashtag), escaped as in any URL.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `until`   | the notes before the one with this id                      |
| `since`   | the notes directly after the one with this id              |

Answers `200` with a [NotePage](#notepage). It is empty if nobody has used the
hashtag. The error is `timeline_off` if a Mastodon server shows nobody the posts
of hashtags.

```http
GET /api/v1/accounts/alice@misskey.example/hashtags/caturday/notes
```

```http
200 OK

{
  "items": [
    {
      "id": "n00001", "createdAt": "2026-12-29T02:36:18.271491414Z",
      "author": {
        "id": "idbob", "username": "bob", "host": "", "name": "The bob",
        "avatarUrl": "https://misskey.example/media/avatar.svg",
        "isBot": false, "emojis": {}
      },
      "hidden": false, "visibility": "public", "localOnly": false,
      "channel": "", "url": "https://misskey.example/notes/n00001",
      "cw": null, "text": "Look at her! #caturday", "emojis": {},
      "files": [], "hasPoll": false, "poll": null, "reply": null,
      "renote": null, "repliesCount": 0, "renotesCount": 0,
      "reactions": [], "accepts": "all"
    }
  ],
  "next": "n00001", "newer": "n00001"
}
```

## Notes of a user

The id is that of the user on the account's server. A
[Profile](following.md#profile) has it, and so has the author of every
note.

### `GET /api/v1/accounts/{account}/users/{id}/notes`

The notes and renotes of a user, without the replies to others.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `until`   | the notes before the one with this id                      |
| `since`   | the notes directly after the one with this id              |

Answers `200` with a [NotePage](#notepage). For a user who blocks the
account, Misskey answers as if there were none.

```http
GET /api/v1/accounts/alice@misskey.example/users/idbob/notes
```

```http
200 OK

{
  "items": [
    {
      "id": "n00001", "createdAt": "2026-12-29T02:35:18.844369357Z",
      "author": {
        "id": "idbob", "username": "bob", "host": "", "name": "The bob",
        "avatarUrl": "https://misskey.example/media/avatar.svg",
        "isBot": false, "emojis": {}
      },
      "hidden": false, "visibility": "public", "localOnly": false,
      "channel": "", "url": "https://misskey.example/notes/n00001",
      "cw": null, "text": "The tulips are out! :tulip:",
      "emojis": {"tulip": "https://misskey.example/media/avatar.svg"},
      "files": [], "hasPoll": false, "poll": null, "reply": null,
      "renote": null, "repliesCount": 1, "renotesCount": 0,
      "reactions": [
        {
          "reaction": ":tulip@.:",
          "url": "https://misskey.example/media/avatar.svg",
          "count": 2, "mine": false,
          "usable": true
        }
      ],
      "accepts": "all"
    }
  ],
  "next": "n00001", "newer": "n00001"
}
```

### `GET /api/v1/accounts/{account}/users/{id}/notes/with-replies`

The same with the replies to others.

Answers `200` with a [NotePage](#notepage).

```http
GET /api/v1/accounts/alice@misskey.example/users/idbob/notes/with-replies
```

```http
200 OK

{
  "items": [
    {
      "id": "n00001", "createdAt": "2026-12-29T02:35:18.859335713Z",
      "author": {
        "id": "idbob", "username": "bob", "host": "", "name": "The bob",
        "avatarUrl": "https://misskey.example/media/avatar.svg",
        "isBot": false, "emojis": {}
      },
      "hidden": false, "visibility": "public", "localOnly": false,
      "channel": "", "url": "https://misskey.example/notes/n00001",
      "cw": null, "text": "The tulips are out! :tulip:",
      "emojis": {"tulip": "https://misskey.example/media/avatar.svg"},
      "files": [], "hasPoll": false, "poll": null, "reply": null,
      "renote": null, "repliesCount": 1, "renotesCount": 0,
      "reactions": [
        {
          "reaction": ":tulip@.:",
          "url": "https://misskey.example/media/avatar.svg",
          "count": 2, "mine": false,
          "usable": true
        }
      ],
      "accepts": "all"
    }
  ],
  "next": "n00001", "newer": "n00001"
}
```

## Photos of users

### `GET /api/v1/accounts/{account}/photos`

The photos of users whom texts mention, where these do not tell them. It
takes one call to the server.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `ids`     | 1 to 40 ids of different users, parted by commas           |

Answers `200` with [UserPhotos](#userphotos). With `photosByName` in
[`can`](pages.md#abilities), it is refused: these servers have an address
with the name for each photo.

```http
GET /api/v1/accounts/alice@mastodon.example/photos?ids=1001,1002
```

```http
200 OK

{"items": {"1001": "https://mastodon.example/media/avatar.svg"}}
```

## Types

### NotePage

| Field       | Type           | Meaning                                   |
|-------------|----------------|-------------------------------------------|
| `items`     | list of [Note](#note) | the newest first                   |
| `next`      | string or null | asks for the older ones after these, as `until` |
| `newer`     | string or null | asks for those that are newer, as `since`. It is null if there is no note yet that they could follow |
| `preparing` | boolean, optional | true while the server is still making the list. There is more in a minute |

### Note

| Field          | Type           | Meaning                                |
|----------------|----------------|----------------------------------------|
| `id`           | string         |                                        |
| `createdAt`    | time           |                                        |
| `author`       | [MisskeyUser](#misskeyuser) |                           |
| `hidden`       | boolean        | the account may not read it. `cw`, `text`, `files` and `poll` are empty then |
| `visibility`   | string         | who can see it. One of `public`, `home`, `followers` and `specified`. The last is a direct note |
| `localOnly`    | boolean        | it stays on its server                 |
| `channel`      | string         | name of the channel it is in, or empty |
| `url`          | string         | its page on the server it comes from, or empty |
| `uri`          | string, optional | its ActivityPub ID, if the server tells. Misskey does not for its own notes |
| `cw`           | string or null | the content warning. An empty one hides the content too |
| `text`         | string         | in MFM, Misskey's markup. Plain text if there is a `content` |
| `emojis`       | map of string  | URLs of the custom emoji in `cw`, `text` and `poll`, by name |
| `files`        | list of [NoteFile](#notefile) |                         |
| `hasPoll`      | boolean        | can be true without a `poll`, if the server left it out |
| `poll`         | [Poll](#poll) or null |                                 |
| `reply`        | [NoteRef](#noteref) or null | the note that it replies to |
| `renote`       | [NoteRef](#noteref) or null | the note that it renotes or quotes |
| `repliesCount` | number         |                                        |
| `renotesCount` | number         |                                        |
| `reactions`    | list of [Reaction](#reaction) | the most frequent first |
| `accepts`      | string         | which reactions the account can add. One of `all`, `likes` and `nonSensitive`. `likes` means only a heart |
| `content`      | list of [ContentNode](#contentnode), optional | the text as a tree, from servers that send HTML |
| `editedAt`     | time or null, optional | when it was changed last       |
| `quoteState`   | string, optional | why a quoted note is not in `renote`. One of `pending`, `refused`, `deleted`, `muted` and `unavailable` |
| `renoted`      | boolean, optional | the account has renoted it. Without it, the account has not, or the server does not tell |
| `quotable`     | string, optional | whether the account may quote it, if its server has rules for that. One of `yes`, `asks` and `no`. With `asks`, the author has to agree before others see what is quoted |
| `filtered`     | [Filtered](#filtered) or null, optional | filters of the account match it |

### NoteRef

| Field     | Type                  | Meaning                              |
|-----------|-----------------------|--------------------------------------|
| `id`      | string                |                                      |
| `deleted` | boolean               | the note is gone                     |
| `note`    | [Note](#note) or null | null without `deleted` means that the server sent no more than the id |

### MisskeyUser

A user of a server, not of mikao.

| Field       | Type          | Meaning                                     |
|-------------|---------------|---------------------------------------------|
| `id`        | string        |                                             |
| `username`  | string        |                                             |
| `host`      | string        | empty for a user of the account's server    |
| `name`      | string        | empty if not set                            |
| `avatarUrl` | string        | may be empty                                |
| `isBot`     | boolean       |                                             |
| `emojis`    | map of string | URLs of the custom emoji in `name`, by name |

### NoteFile

| Field          | Type    | Meaning                                       |
|----------------|---------|-----------------------------------------------|
| `id`           | string  |                                               |
| `name`         | string  |                                               |
| `type`         | string  | the MIME type                                 |
| `size`         | number  | in bytes                                      |
| `url`          | string  |                                               |
| `thumbnailUrl` | string  | a small still picture of it, or empty         |
| `description`  | string  | empty if there is none                        |
| `sensitive`    | boolean |                                               |
| `width`        | number  | in pixels, or 0 if unknown                    |
| `height`       | number  | likewise                                      |
| `keptUntil`    | time or null, optional | when the server deletes a file that was uploaded, if no note has it by then |

### Poll

| Field         | Type              | Meaning                              |
|---------------|-------------------|--------------------------------------|
| `multiple`    | boolean           | one may vote for several choices     |
| `expiresAt`   | time or null      | null if it does not end              |
| `choices`     | list of [PollChoice](#pollchoice) | their order counts for [voting](writing.md#post-apiv1accountsaccountnotesidvotes) |
| `votesHidden` | boolean, optional | the server tells the votes only at the end. They are 0 until then |
| `voters`      | number or null, optional | how many users have voted     |
| `closed`      | boolean, optional | the account cannot vote, or not any more |

### PollChoice

| Field   | Type    | Meaning                 |
|---------|---------|-------------------------|
| `text`  | string  |                         |
| `votes` | number  |                         |
| `mine`  | boolean | the account has chosen it |

### Reaction

| Field      | Type    | Meaning                                           |
|------------|---------|---------------------------------------------------|
| `reaction` | string  | an emoji, or a custom one as `:name@host:`, with the host `.` for the account's server |
| `url`      | string  | of a custom emoji, or empty                       |
| `count`    | number  |                                                   |
| `mine`     | boolean | the account has reacted with it                   |
| `usable`   | boolean | the account can react with the same emoji, or with that of `ownUrl` |
| `ownUrl`   | string, optional | of the custom emoji of the account's server with the same name as this one of another server, if the account can use it |

### UserReaction

| Field      | Type                        | Meaning                       |
|------------|-----------------------------|-------------------------------|
| `id`       | string                      | of the reaction. Some servers let a user have several |
| `user`     | [MisskeyUser](#misskeyuser) |                               |
| `reaction` | string                      | as in [Reaction](#reaction)   |

### Hashtags

| Field   | Type                          | Meaning                     |
|---------|-------------------------------|-----------------------------|
| `items` | list of [Hashtag](#hashtag)   |                             |

### Hashtag

| Field   | Type    | Meaning                                           |
|---------|---------|---------------------------------------------------|
| `name`  | string  | without `#`                                       |
| `users` | number  | how many have used it lately. Misskey counts the most within any ten minutes of the last hours, Mastodon those of today and yesterday, so numbers of the two do not compare |

### ContentNode

A part of a text. Its kind says which of the other fields it has.

| Field      | Type             | Meaning                                  |
|------------|------------------|------------------------------------------|
| `kind`     | string           | One of `paragraph`, `pre`, `quote`, `list`, `orderedList`, `item`, `cut`, `text`, `break`, `bold`, `italic`, `underline`, `strike`, `ruby`, `code`, `link`, `mention` and `tag`. After `cut`, the text went on but was too long |
| `text`     | string, optional |                                          |
| `url`      | string, optional | of a link, with `http` or `https`        |
| `id`       | string, optional | of the user of a mention                 |
| `username` | string, optional | of a mention                             |
| `host`     | string, optional | of a mention                             |
| `in`       | list of [ContentNode](#contentnode), optional | what is inside |

### Filtered

| Field    | Type           | Meaning                                      |
|----------|----------------|----------------------------------------------|
| `by`     | list of string | names of the filters                         |
| `hidden` | boolean        | the filters hide the note for good. Nothing but its `id` and `createdAt` means anything then. Otherwise, cover it until the reader asks for it |

### Thread

| Field       | Type                  | Meaning                            |
|-------------|-----------------------|------------------------------------|
| `note`      | [Note](#note)         |                                    |
| `ancestors` | list of [Note](#note) | what it replies to, directly or not, the nearest last |
| `replies`   | [Replies](#replies) |                                    |
| `tooLong`   | boolean, optional     | the server sends threads only as a whole, and this one is too long. There is only the note |

### Replies

| Field   | Type                    | Meaning                             |
|---------|-------------------------|-------------------------------------|
| `items` | list of [Reply](#reply) | the oldest first                    |
| `next`  | string or null          | asks for the next part, as `after`  |

### Reply

| Field     | Type          | Meaning                                    |
|-----------|---------------|--------------------------------------------|
| `note`    | [Note](#note) | a reply or a quote                         |
| `replies` | [Replies](#replies) or null | those to this one, or null if they were not loaded |

### UserPhotos

| Field   | Type          | Meaning                                  |
|---------|---------------|------------------------------------------|
| `items` | map of string | URLs by the ids of the users. Those without a photo, or unknown to the server, are missing |
