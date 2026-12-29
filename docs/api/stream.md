# Stream

A WebSocket that tells an open page what happens in one account: new
notes of a timeline, changes of notes, notifications and their number.

It tells only what is new while it is open. Everything else, and what
was missed, has to be [read](reading.md).

## Opening it

### `GET /api/v1/accounts/{account}/stream`

| Parameter    | Meaning                                                 |
|--------------|---------------------------------------------------------|
| `connection` | the `id` of the [connection](connections.md#connection) that the page shows. It must not be missing |

The request has the cookie of the session like all others. No
subprotocol is needed.

    wss://mikao.example/api/v1/accounts/alice@misskey.example/stream?connection=<id>

Two things are refused before the WebSocket opens, with an
[error](README.md#errors) as JSON:

- a request [from another site](README.md#requests-from-other-sites),
  with `cross_origin`. A browser always sends an `Origin`, which has to
  be that of mikao.
- a request that does not ask for a WebSocket, with `not_logged_in`,
  `not_found` or `upgrade_required`.

```http
GET /api/v1/accounts/alice@misskey.example/stream
```

```http
426 Upgrade Required

{
  "error": {
    "code": "upgrade_required",
    "message": "This has to be opened as a WebSocket."
  }
}
```

Everything else is checked after the WebSocket has opened, as browsers
do not tell a script why one was refused. If something is wrong, mikao
closes it at once with one of the [codes below](#how-it-ends).

A user can have 20 open streams. All that watch the same connection
share one WebSocket to its server. While it is open, and for some
minutes more, a Misskey server may show the account as online.

## What the client sends

Text messages with a [StreamRequest](#streamrequest) as JSON, whenever
something changes on the page. None is needed for notifications: these
come from the beginning.

```json
{"timelines": ["home"], "watch": ["n00001"], "unwatch": []}
```

- `timelines` counts anew with every message. Without any, no timeline is
  told any more. `live` comes for each that was not there before.
- `watch` and `unwatch` add to what was said before and take away from
  it.
- A stream watches 700 notes at most. Changes of further ones are not
  told.
- A message may have 64 KiB. mikao reads at most 50 in a second.

A message that is no such JSON, names a timeline that the server does not
have (`timelines` in [`can`](pages.md#abilities)) or has a
malformed id ends the stream with the code 1000. One that is too large
ends it with 1009. These are mistakes of the client, so do not repeat
them.

### StreamRequest

| Field      | Type           | Meaning                                    |
|------------|----------------|--------------------------------------------|
| `timelines` | list of string | those of which to tell new notes. Each is one of `home`, `local`, `social` and `global` |
| `timeline` | string or null, optional | one more, for pages that were loaded before there was `timelines`. One of `home`, `local`, `social` and `global` |
| `watch`    | list of string | ids of notes of which to tell changes      |
| `unwatch`  | list of string | ids of notes of which not to tell them any more |

## What mikao sends

Text messages with a [StreamMessage](#streammessage) as JSON. All have
all fields. Those that do not belong to the type are null.

| Type           | Fields                       | Meaning                       |
|----------------|------------------------------|-------------------------------|
| `live`         | `timeline`                   | from now on, all new notes of the timeline are told, or all notifications if it is null. Ask now for what came before, with `since` |
| `down`         |                              | mikao has lost the server. Nothing is live until `live` comes again |
| `note`         | `timeline`, `note`           | the timeline has a new note. A late one from another server can belong between older ones |
| `changed`      | `noteId`, `note`             | a watched note is now like this, or gone if `note` is null |
| `notification` | `notification`               | there is a new one            |
| `unread`       | `unread`, `followRequests`   | the number of unread notifications, and whether somebody asks to follow the account |
| `alive`        |                              | nothing. It comes every 25 seconds |

Changes of a note come some seconds late and not each by itself. mikao
reads the note again, at most every 10 seconds.

Mastodon servers tell of edited and deleted posts only, not of
favourites, boosts, votes and replies. So mikao asks once a minute for up
to 100 of the watched notes, those first that it has not asked for the
longest, and sends `changed` for those that are not as before. It asks
for the number of unread notifications as often. If such a server has no
working stream, `live` does not come, and the client has to
[ask](reading.md) as it does after `down`.

This is the beginning of a stream, for the request above:

```json
{
  "type": "live", "timeline": null, "noteId": null, "note": null,
  "notification": null, "unread": null, "followRequests": null
}
{
  "type": "unread", "timeline": null, "noteId": null, "note": null,
  "notification": null, "unread": 0, "followRequests": false
}
{
  "type": "live", "timeline": "home", "noteId": null, "note": null,
  "notification": null, "unread": null, "followRequests": null
}
```

Then bob posts a note:

```json
{
  "type": "note", "timeline": "home", "noteId": null,
  "note": {
    "id": "n00009", "createdAt": "2026-12-29T02:37:49.597287349Z",
    "author": {
      "id": "idbob", "username": "bob", "host": "", "name": "The bob",
      "avatarUrl": "https://misskey.example/media/avatar.svg",
      "isBot": false, "emojis": {}
    },
    "hidden": false, "visibility": "public", "localOnly": false,
    "channel": "", "url": "https://misskey.example/notes/n00009",
    "cw": null, "text": "New on the page", "emojis": {}, "files": [],
    "hasPoll": false, "poll": null, "reply": null, "renote": null,
    "repliesCount": 0, "renotesCount": 0, "reactions": [],
    "accepts": "all"
  },
  "notification": null, "unread": null, "followRequests": null
}
```

### StreamMessage

| Field            | Type            | Meaning                             |
|------------------|-----------------|-------------------------------------|
| `type`           | string          | One of `live`, `down`, `note`, `changed`, `notification`, `unread` and `alive` |
| `timeline`       | string or null  | One of `home`, `local`, `social` and `global` |
| `noteId`         | string or null  |                                     |
| `note`           | [Note](reading.md#note) or null |                     |
| `notification`   | [Notification](notifications.md#notification) or null | |
| `unread`         | number or null  |                                     |
| `followRequests` | boolean or null |                                     |

## Is the other side still there

Every 25 seconds mikao sends a ping, which browsers answer by
themselves. If no answer comes within 10 seconds, the stream ends.
Scripts cannot see pings, so a message `alive` follows each. A client
that has heard nothing for a minute should close the WebSocket and open
another one.

A client that takes its messages too slowly loses the stream too, after
256 messages or 2 MiB that wait.

## How it ends

| Code   | Meaning                                      | What to do         |
|--------|----------------------------------------------|--------------------|
| `4401` | there is no valid session, or it has just ended | try once more after a few seconds: a change of the password in another tab gives the browser a new session. Then log in |
| `4403` | the connection does not exist, cannot be used, or is not the one that was named. Or its server has no stream | do not connect again. Load the page, which says what is wrong |
| `4429` | too many streams are open                    | wait some minutes  |
| `4503` | the client was too slow, the access token was replaced, or mikao ends or has a problem | connect again soon |
| other  | the network or a proxy, or a mistake of the client | connect again soon, unless the client was wrong |

Before connecting again, wait for a random time between 1.5 and 3
seconds, and twice as long each time up to 2 minutes. So a restart of
mikao does not bring all clients back at once. Begin anew once a stream
has lasted for a minute.

After every new `live`, ask for what is new since the last thing that
the client has. Watch and follow everything again: another stream knows
nothing of the one before.

mikao checks every 30 seconds whether a stream may still go on, and
mostly notices at once when a session or a connection ends.
