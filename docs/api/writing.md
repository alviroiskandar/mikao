# Writing notes

mikao cannot do any of this with accounts on Mastodon servers yet. The
error is `not_supported`.

## Posting once

A server posts a note as often as it is asked to. So everything that
makes a note takes a **`key`**, which the client makes up for each draft:
20 to 64 letters, digits or hyphens, such as a random UUID. Store it with
the draft before the first request goes out. The header
[`Mikao-Connection`](README.md#accounts-in-urls) keeps the draft from
being posted with the wrong account.

A key belongs to one connection; with another one it posts again.
Posting, renoting and [scheduling](scheduled.md) share it: use a new one
for everything that is to be a note of its own.

If no answer came, send **the same request with the same key** again.
mikao may still be posting the note, as it goes on when the client is
gone. What the same key leads to depends on what became of the first
request:

| First request                   | Same key, same content     | Same key, another content |
|---------------------------------|----------------------------|---------------------------|
| was posted                      | `201` with that note       | `key_used`                |
| was refused, or not sent        | posts                      | posts                     |
| is being sent                   | `still_sending`: try again in a moment | `key_used`    |
| nobody knows whether it was posted | `outcome_unknown`, without asking the server | `key_used` |
| was scheduled                   | `already_scheduled`        | `already_scheduled`       |

- After `outcome_unknown` the key does not post any more. Only a person
  can look whether the note is there, and send it again as a new draft
  with a new key.
- `still_sending`, `key_used` and `already_scheduled` are about the
  first request too: a note may be there or on its way. Do not send the
  draft with a new key because of them.
- Any other error with a `code` says that this request has posted
  nothing. Keep the key when you send the draft again, also with a
  corrected content: if an earlier request has posted it after all, the
  key shows that.
- An answer that does not come from mikao, such as a 502 of a proxy,
  counts as none: send the same request with the same key.
- A request that has not come to an end after two minutes counts as
  unknown.
- mikao remembers a key for a week from the first request, and that of a
  scheduled post until a week after it was posted or cancelled. **After
  that, do not rely on it: the same key can post again.** Do not send old
  drafts again by themselves.
- The content is all of `post`, or for a renote the note and the
  `visibility` as they were written: an empty one is another content
  than the visibility that it stands for.

What else can be repeated after a missing answer:

| Operation                  | Repeating it                                |
|----------------------------|---------------------------------------------|
| reacting, taking it back   | does no harm                                |
| voting                     | does not count twice; the error is `already_voted` |
| deleting                   | is `not_found_on_server` if it is gone      |
| describing a file          | does no harm                                |
| [uploading](uploads.md)    | makes a second file                         |

## Preparing

### `GET /api/v1/accounts/{account}/composer`

What one has to know to write a note: the limits of the server, and for
a reply or a quote the other note and who may see the new one.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `reply`   | id of the note to reply to                                 |
| `quote`   | id of the note to quote. Not together with `reply`         |

Answers `200` with a [Composer](#composer). The limits are cached, so
for a note of its own this mostly takes no call. Another note takes one,
and a reply to a direct note one more for each of its recipients.

Errors: `note_hidden`, `not_to_pass_on`.

```http
GET /api/v1/accounts/alice@misskey.example/composer?reply=n00001
```

```http
200 OK

{
  "textLimit": 3000, "cwLimit": 100, "fileLimit": 10485760,
  "maxFiles": 16, "descriptionLimit": 512, "maxChoices": 10,
  "choiceLimit": 50, "localNotes": "kept",
  "target": {
    "note": {
      "id": "n00001", "createdAt": "2026-12-29T02:35:18.569999169Z",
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
    },
    "quote": false,
    "visibilities": ["public", "home", "followers", "specified"],
    "localOnly": false,
    "recipients": [
      {
        "id": "idbob", "username": "bob", "host": "", "name": "The bob",
        "avatarUrl": "https://misskey.example/media/avatar.svg",
        "isBot": false, "emojis": {}
      }
    ],
    "omitted": 0
  }
}
```

### `GET /api/v1/accounts/{account}/recipients`

Finds a user by name, as recipient of a direct note. It may have the
server look for the user on another one.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `name`    | `@user`, or `@user@host` for one of another server         |

Answers `200` with a [MisskeyUser](reading.md#misskeyuser). The error is
`user_unresolved` if the other server does not answer or has no such
user, and `not_found_on_server` if the account's own has none.

```http
GET /api/v1/accounts/alice@misskey.example/recipients?name=@bob
```

```http
200 OK

{
  "id": "idbob", "username": "bob", "host": "", "name": "Bob",
  "avatarUrl": "", "isBot": false, "emojis": {}
}
```

### `GET /api/v1/accounts/{account}/emojis`

The custom emoji of the account's server. There can be thousands, in an
answer of megabytes. mikao caches them for 15 minutes.

Answers `200` with an [EmojiList](#emojilist).

```http
GET /api/v1/accounts/alice@misskey.example/emojis
```

```http
200 OK

{
  "items": [
    {
      "name": "tulip",
      "url": "https://misskey.example/media/avatar.svg",
      "category": "flowers", "aliases": ["flower"]
    }
  ]
}
```

### `GET /api/v1/accounts/{account}/recent-emojis`

The last 30 emoji that were used with the account through mikao, in
reactions and in texts. Reacting adds the emoji, unless the note accepts
only a heart.

Answers `200` with [RecentEmojis](#recentemojis).

```http
GET /api/v1/accounts/alice@misskey.example/recent-emojis
```

```http
200 OK

{"items": [":tulip:", "🎉"]}
```

### `POST /api/v1/accounts/{account}/recent-emojis`

Tells that an emoji was put into a text. It becomes the first of the
recent ones.

| Field   | Type   | Meaning                                        |
|---------|--------|------------------------------------------------|
| `emoji` | string | an emoji, or `:name:` for a custom one of the account's server |

Answers `204`.

```http
POST /api/v1/accounts/alice@misskey.example/recent-emojis
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{"emoji": ":tulip:"}
```

```http
204 No Content
```

## Making notes

### `POST /api/v1/accounts/{account}/notes`

Posts a note, a reply or a quote, visible to others at once.

| Field        | Type          | Meaning                                   |
|--------------|---------------|-------------------------------------------|
| `key`        | string        | see [Posting once](#posting-once)         |
| `post`       | [Post](#post) | the content                               |

Answers `201` with a [Posted](#posted).

mikao reads the note that is replied to or quoted first, and refuses a
wider visibility than that one has. The error is `invalid` with the
field `visibility` then.

Errors: those of [Posting once](#posting-once), and of
[Writing](README.md#writing). `blocked` if the author of the other note
blocks the account.

```http
POST /api/v1/accounts/alice@misskey.example/notes
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{
  "key": "6d3f1b0c-5a0e-4a53-9a4e-1f0f6c1f7f11",
  "post": {
    "text": "Mine come next week.", "cw": "", "visibility": "public",
    "recipientIds": [], "localOnly": false, "replyId": "n00001",
    "quoteId": "", "fileIds": [], "poll": null
  }
}
```

```http
201 Created

{
  "account": "alice@misskey.example", "id": "n00003",
  "note": {
    "id": "n00003", "createdAt": "2026-12-29T02:37:18.343256589Z",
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
        "id": "n00001", "createdAt": "2026-12-29T02:35:18.343262188Z",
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
    },
    "renote": null, "repliesCount": 0, "renotesCount": 0,
    "reactions": [], "accepts": "all"
  },
  "warning": ""
}
```

### `POST /api/v1/accounts/{account}/notes/{id}/renotes`

Renotes a note, visible to others at once. An account can renote the
same note several times.

| Field        | Type   | Meaning                                          |
|--------------|--------|--------------------------------------------------|
| `key`        | string | see [Posting once](#posting-once)                |
| `visibility` | string | `public`, `home` or `followers`, but not wider than that of the note. Empty for the same as the note has |

Answers `201` with a [Posted](#posted). It has the id of the renote,
which it takes to take it back.

The errors are the same as for a note.

```http
POST /api/v1/accounts/alice@misskey.example/notes/n00001/renotes
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{
  "key": "0f7a5f0e-33a7-4a0c-8a55-2b1c5e2a9d10",
  "visibility": ""
}
```

```http
201 Created

{
  "account": "alice@misskey.example", "id": "n00005",
  "note": {
    "id": "n00005", "createdAt": "2026-12-29T02:37:18.434931303Z",
    "author": {
      "id": "idalice", "username": "alice", "host": "",
      "name": "The alice",
      "avatarUrl": "https://misskey.example/media/avatar.svg",
      "isBot": false, "emojis": {}
    },
    "hidden": false, "visibility": "public", "localOnly": false,
    "channel": "", "url": "https://misskey.example/notes/n00005",
    "cw": null, "text": "", "emojis": {}, "files": [], "hasPoll": false,
    "poll": null, "reply": null,
    "renote": {
      "id": "n00001", "deleted": false,
      "note": {
        "id": "n00001", "createdAt": "2026-12-29T02:34:18.434937442Z",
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
    "repliesCount": 0, "renotesCount": 0, "reactions": [],
    "accepts": "all"
  },
  "warning": ""
}
```

## Taking back

### `DELETE /api/v1/accounts/{account}/notes/{id}`

Deletes a note of the account for good. Some servers delete the replies
to it and the quotes of it as well, whoever wrote them. mikao looks
first who has written the note, which takes a second call.

Answers `204`. The error is `not_own_note` for a note of somebody else,
also if the account is a moderator.

```http
DELETE /api/v1/accounts/alice@misskey.example/notes/n00004
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
204 No Content
```

### `DELETE /api/v1/accounts/{account}/renotes/{id}`

Takes a renote back. The id is that of the renote, not of the original.
It is refused for a note that is not a mere renote, so quotes stay.

Answers `204`.

```http
DELETE /api/v1/accounts/alice@misskey.example/renotes/n00005
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
204 No Content
```

## Reacting and voting

After each of these, mikao reads the note again, which takes a second
call. If only that fails, `note` is null in the answer, and the change
was made.

### `PUT /api/v1/accounts/{account}/notes/{id}/reaction`

Reacts to a note, in place of the reaction that the account may have
there.

| Field      | Type   | Meaning                                            |
|------------|--------|----------------------------------------------------|
| `reaction` | string | an emoji, or `:name:` for a custom one of the account's server |

Answers `200` with a [ChangedNote](#changednote). If the note does not
accept the reaction, the server takes a heart in its place, which shows
in the answer.

```http
PUT /api/v1/accounts/alice@misskey.example/notes/n00001/reaction
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{"reaction": ":tulip:"}
```

```http
200 OK

{
  "account": "alice@misskey.example",
  "note": {
    "id": "n00001", "createdAt": "2026-12-29T02:34:18.481213451Z",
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
    "renote": null, "repliesCount": 1, "renotesCount": 1,
    "reactions": [
      {
        "reaction": ":tulip@.:",
        "url": "https://misskey.example/media/avatar.svg", "count": 3,
        "mine": true,
        "usable": true
      }
    ],
    "accepts": "all"
  }
}
```

### `DELETE /api/v1/accounts/{account}/notes/{id}/reaction`

Takes the reaction of the account back. It is no error if there is none.

Answers `200` with a [ChangedNote](#changednote).

```http
DELETE /api/v1/accounts/alice@misskey.example/notes/n00001/reaction
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
```

```http
200 OK

{
  "account": "alice@misskey.example",
  "note": {
    "id": "n00001", "createdAt": "2026-12-29T02:34:18.50343539Z",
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
    "renote": null, "repliesCount": 1, "renotesCount": 1,
    "reactions": [
      {
        "reaction": ":tulip@.:",
        "url": "https://misskey.example/media/avatar.svg", "count": 2,
        "mine": false,
        "usable": true
      }
    ],
    "accepts": "all"
  }
}
```

### `POST /api/v1/accounts/{account}/notes/{id}/votes`

Votes in the poll of a note. **A vote cannot be taken back.** If the
poll allows several choices, each takes a request of its own.

| Field    | Type   | Meaning                                              |
|----------|--------|------------------------------------------------------|
| `choice` | number | the place in `choices`, beginning with 0. It must not be missing |

Answers `200` with a [ChangedNote](#changednote).

Errors: `already_voted`, `poll_ended`.

```http
POST /api/v1/accounts/alice@misskey.example/notes/n00002/votes
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{"choice": 1}
```

```http
200 OK

{
  "account": "alice@misskey.example",
  "note": {
    "id": "n00002", "createdAt": "2026-12-29T02:35:18.524789181Z",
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
        {"text": "Peonies", "votes": 2, "mine": true}
      ]
    },
    "reply": null, "renote": null, "repliesCount": 0, "renotesCount": 0,
    "reactions": [], "accepts": "all"
  }
}
```

## Types

### Post

What to post. For a new note, `text` or a file or a poll has to be
there, and `visibility` always.

| Field          | Type           | Meaning                                |
|----------------|----------------|----------------------------------------|
| `text`         | string         | in MFM, at most `textLimit` characters |
| `cw`           | string         | the content warning, or empty for none |
| `visibility`   | string         | One of `public`, `home`, `followers` and `specified` |
| `recipientIds` | list of string | ids of users who get a direct note, at most 50, besides those whom it mentions and the author of the note it replies to. Only with `specified` |
| `localOnly`    | boolean        | it is to stay on the server            |
| `replyId`      | string         | id of the note that it replies to, or empty |
| `quoteId`      | string         | id of the note that it quotes, or empty |
| `fileIds`      | list of string | [files](uploads.md) in the drive of the account, at most 16 |
| `poll`         | [PostPoll](#postpoll) or null |                         |

### PostPoll

| Field      | Type           | Meaning                                    |
|------------|----------------|--------------------------------------------|
| `choices`  | list of string | 2 to 10 different ones, with at most 50 characters each |
| `multiple` | boolean        | one may vote for several                   |
| `openFor`  | number         | seconds from posting until it ends, or 0 for no end |

### Posted

| Field     | Type           | Meaning                                     |
|-----------|----------------|---------------------------------------------|
| `account` | string         | that has posted it                          |
| `id`      | string         | of the note                                 |
| `note`    | [Note](reading.md#note) or null | null if the server did not describe it. It was posted all the same. For a repeated request, it can also have been deleted since |
| `warning` | string         | for people: what the server has changed about who can see the note. Empty if nothing |

### ChangedNote

| Field     | Type           | Meaning                                     |
|-----------|----------------|---------------------------------------------|
| `account` | string         |                                             |
| `note`    | [Note](reading.md#note) or null | as it is now, or null if it could not be read. The change was made all the same |

### Composer

| Field              | Type   | Meaning                                    |
|--------------------|--------|--------------------------------------------|
| `textLimit`        | number | characters in a text, or 0 if not known    |
| `cwLimit`          | number | characters in a content warning            |
| `fileLimit`        | number | bytes in a file                            |
| `maxFiles`         | number | files of a note                            |
| `descriptionLimit` | number | characters in the description of a file    |
| `maxChoices`       | number | choices of a poll                          |
| `choiceLimit`      | number | characters in each                         |
| `localNotes`       | string | whether a note can stay on the server. One of `kept`, `leave` and `unsure`. With `leave` the server sends every note to others |
| `target`           | [Target](#target) or null | the note to reply to or to quote |

### Target

| Field          | Type           | Meaning                                |
|----------------|----------------|----------------------------------------|
| `note`         | [Note](reading.md#note) |                               |
| `quote`        | boolean        | false for a reply                      |
| `visibilities` | list of string | the possible ones, the widest first    |
| `localOnly`    | boolean        | the new note stays on the server in any case |
| `recipients`   | list of [MisskeyUser](reading.md#misskeyuser) | who gets a reply that is a direct note |
| `omitted`      | number         | how many others take part, but are left out |

### EmojiList

| Field   | Type                    | Meaning |
|---------|-------------------------|---------|
| `items` | list of [Emoji](#emoji) |         |

### Emoji

| Field        | Type              | Meaning                               |
|--------------|-------------------|---------------------------------------|
| `name`       | string            |                                       |
| `url`        | string            |                                       |
| `category`   | string, optional  |                                       |
| `aliases`    | list of string, optional |                                |
| `sensitive`  | boolean, optional | some notes do not accept it as a reaction |
| `localOnly`  | boolean, optional | only for notes of the same server     |
| `restricted` | boolean, optional | it takes a role to react with it      |

### RecentEmojis

| Field   | Type           | Meaning                                          |
|---------|----------------|--------------------------------------------------|
| `items` | list of string | the newest first: emoji, and `:name:` for custom ones. The server may have removed some of these since |
