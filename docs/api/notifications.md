# Notifications

Reading notifications marks none of them as read. For accounts on
Mastodon servers that were connected before mikao did this, all of it
can take [another
approval](connections.md#post-apiv1accountsaccountmiauth); the error is
`approval_needed`.

### `GET /api/v1/accounts/{account}/notifications`

The notifications of the account, the newest first. Reactions to one
note that follow each other are one entry, and so are renotes of one
note.

| Parameter | Meaning                                                    |
|-----------|------------------------------------------------------------|
| `until`   | those before the one with this id                          |
| `since`   | those directly after the one with this id, up to 100       |

Answers `200` with a [NotificationPage](#notificationpage). It takes one
call, and for the newest part others for the numbers. Misskey allows 30
calls in 30 seconds for an account, over all its programs.

```http
GET /api/v1/accounts/alice@misskey.example/notifications
```

```http
200 OK

{
  "items": [
    {
      "id": "m00002", "createdAt": "2026-12-29T02:37:19.135436229Z",
      "type": "follow", "misskeyType": "follow",
      "by": [
        {
          "user": {
            "id": "iddave", "username": "dave", "host": "",
            "name": "The dave",
            "avatarUrl": "https://misskey.example/media/avatar.svg",
            "isBot": false, "emojis": {}
          },
          "reaction": "", "reactionUrl": ""
        }
      ],
      "note": null, "subject": "", "text": ""
    },
    {
      "id": "m00001", "createdAt": "2026-12-29T02:36:19.135439656Z",
      "type": "reaction", "misskeyType": "reaction",
      "by": [
        {
          "user": {
            "id": "idbob", "username": "bob", "host": "",
            "name": "The bob",
            "avatarUrl": "https://misskey.example/media/avatar.svg",
            "isBot": false, "emojis": {}
          },
          "reaction": ":tulip:",
          "reactionUrl": "https://misskey.example/media/avatar.svg"
        }
      ],
      "note": {
        "id": "n00003", "createdAt": "2026-12-29T02:37:19.135444703Z",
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
            "createdAt": "2026-12-29T02:35:19.135451333Z",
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
      "subject": "", "text": ""
    }
  ],
  "next": "m00001", "newest": "m00002", "unread": 2,
  "followRequests": false
}
```

### `POST /api/v1/accounts/{account}/notifications/read`

Marks the notifications of the account as read, for all of its programs.
Send it only once the user has really seen the newest one. If there are
newer ones than that, nothing is marked, and the answer has them.

| Field  | Type   | Meaning                                                |
|--------|--------|--------------------------------------------------------|
| `seen` | string | `newest` of what the user has seen, or empty if they have seen that there are none. It must not be missing |

Answers `200` with a [ReadMark](#readmark). It takes up to three calls
to a Misskey server and four to a Mastodon server. The same request can
be repeated without harm.

```http
POST /api/v1/accounts/alice@misskey.example/notifications/read
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{"seen": "m00002"}
```

```http
200 OK

{
  "marked": true,
  "newer": {
    "items": [], "next": null, "newest": null, "unread": null,
    "followRequests": null
  },
  "unchecked": false
}
```

### `GET /api/v1/me/unread-notifications`

How many notifications are unread, for all accounts of the user that can
be used. It waits 2 seconds at most for the servers, and answers null
for those that take longer. A number can be 50 seconds old, so there is
no use in asking more often than once a minute.

Answers `200` with [UnreadCounts](#unreadcounts).

This counts as use of the session. On Misskey, it also counts as a visit
of the account on that day.

```http
GET /api/v1/me/unread-notifications
```

```http
200 OK

{
  "accounts": [
    {
      "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "unread": 2,
      "followRequests": false
    }
  ]
}
```

## Types

### NotificationPage

| Field            | Type            | Meaning                             |
|------------------|-----------------|-------------------------------------|
| `items`          | list of [Notification](#notification) | the newest first |
| `next`           | string or null  | asks for the older ones, as `until` |
| `newest`         | string or null  | what to send as `seen`, or as `since` for newer ones. Null without any |
| `unread`         | number or null  | how many are unread. Null if not known, and on all but the newest part |
| `followRequests` | boolean or null | somebody asks to follow the account. Null whenever `unread` is |
| `heldBack`       | [HeldBack](#heldback) or null, optional | what the server keeps apart |

### Notification

| Field         | Type             | Meaning                               |
|---------------|------------------|---------------------------------------|
| `id`          | string           | of the newest one in the entry        |
| `createdAt`   | time             | of the newest one in the entry        |
| `type`        | string           | One of `note`, `follow`, `mention`, `reply`, `renote`, `quote`, `reaction`, `pollEnded`, `scheduledNotePosted`, `scheduledNotePostFailed`, `receiveFollowRequest`, `followRequestAccepted`, `roleAssigned`, `chatRoomInvitationReceived`, `achievementEarned`, `exportCompleted`, `login`, `createToken`, `app`, `test`, `edited`, `quotedEdited`, `followsLost`, `moderationWarning`, `yearInReview`, `userSignedUp`, `userReported`, `collected`, `collectionEdited` and `other`. The last is one that mikao does not know |
| `misskeyType` | string           | what the server calls the type        |
| `by`          | list of [NotificationUser](#notificationuser) | who caused it, the newest first. May be empty |
| `note`        | [Note](reading.md#note) or null | what it is about: the new note for a reply, a mention or a quote, and the original for a reaction or a renote |
| `subject`     | string           | what else it is about, such as a role, or empty |
| `text`        | string           | what an app says, or somebody who accepted a request |
| `url`         | string, optional | a page of the server with more about it |

### NotificationUser

| Field         | Type                                  | Meaning        |
|---------------|---------------------------------------|----------------|
| `user`        | [MisskeyUser](reading.md#misskeyuser) |                |
| `reaction`    | string                                | an emoji, or `:name:` for a custom one. Empty if it is not about a reaction |
| `reactionUrl` | string                                | of a custom emoji, or empty |

### HeldBack

Notifications that a Mastodon server keeps apart, as the settings of the
account say. They are neither in lists nor counted.

| Field           | Type           | Meaning                               |
|-----------------|----------------|---------------------------------------|
| `users`         | number or null | who caused them. Null if not known    |
| `notifications` | number or null | how many. Null if not known           |
| `others`        | boolean        | there can be more, of which the server does not say how many |
| `url`           | string         | the page of the server that shows them |

### ReadMark

| Field       | Type    | Meaning                                          |
|-------------|---------|--------------------------------------------------|
| `marked`    | boolean | false if there were newer ones. All stay unread then |
| `newer`     | [NotificationPage](#notificationpage) | the newer ones. If `marked` is true, they came at the same moment, and may be read or not |
| `unchecked` | boolean | they were marked, but the server failed to say whether others came at the same moment |

### UnreadCounts

| Field      | Type                                | Meaning |
|------------|-------------------------------------|---------|
| `accounts` | list of [UnreadCount](#unreadcount) |         |

### UnreadCount

| Field            | Type            | Meaning                             |
|------------------|-----------------|-------------------------------------|
| `id`             | string          | of the connection                   |
| `account`        | string          |                                     |
| `unread`         | number or null  | null if not known at the moment     |
| `followRequests` | boolean or null | somebody asks to follow the account |
