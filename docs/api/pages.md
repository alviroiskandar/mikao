# Data of pages

Every page of the web interface has its data as JSON too. A browser gets
it inside the document that it loads first, and asks for it alone when
the reader goes on to another page.

### `GET /api/v1/pages/{path}`

The [View](#view) of the page at `/{path}`, with the same parameters,
such as `?until=` for a timeline. The path of the front page is empty:
`/api/v1/pages/`.

Answers `200` with a [View](#view).

What goes wrong is mostly a page as well:

| Status           | Body                                                   |
|------------------|--------------------------------------------------------|
| 401              | an [error](README.md#errors), `not_logged_in`. The browser loads the document, which leads to the login |
| 409              | an error, `load_document`: the page is another one, for example as the account is spelled differently. The document leads there |
| 404              | a [View](#view) with the page `not-found`. It is also there for what the reader may not see, and for wrong parameters |
| 403, 404, 429, 503 | a View with the page `server-problem`, if the server of the account fails or refuses |
| 500              | a View with the page `server-error`                    |

A connection that cannot be used is no error: the status is 200, and the
page is `account-unusable`.

Pages of an account ask its server like the operations do, and wait for
30 seconds at most.

```http
GET /api/v1/pages/
```

```http
200 OK

{
  "theme": "system", "user": {"name": "alice", "administration": []},
  "page": {"name": "start", "data": {"open": true}}, "account": null,
  "accounts": [
    {
      "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "address": "alice@misskey.example", "userId": "idalice",
      "displayName": "",
      "avatarUrl": "", "scheduledProblems": 0,
      "can": {
        "timelines": ["home", "local", "social", "global"],
        "write": true, "follow": true, "notifications": true,
        "reactions": true, "namesRecipients": false,
        "votesTogether": false, "sensitiveNotes": false,
        "keepsFiles": true, "markup": true, "followsMoved": true,
        "live": true, "tellsAll": true, "showsOnline": true,
        "photosByName": true, "homeEnds": false, "words": "notes"
      },
      "lacks": [], "state": "active"
    }
  ]
}
```

## Paths

`{account}` is as in [other URLs](README.md#accounts-in-urls), but only
in the one spelling that mikao writes. Pages not marked otherwise are
for everybody who is logged in.

| Path                             | Page                  | Parameters |
|----------------------------------|-----------------------|------------|
| `/`                              | `front` for everybody, `start` for those who are logged in. With the cookie `mode=advanced` it leads them to `/columns` | |
| `/accounts`                      | `start`               |            |
| `/columns`                       | `columns`             |            |
| `/login`                         | `login`, for everybody | `next`, where to go afterward |
| `/settings/account`              | `account-settings`    |            |
| `/settings/connections`          | `connection-settings` | `after`    |
| `/settings/connections/miauth`   | `miauth-return`, for everybody | those that a server adds. They are ignored |
| `/admin`                         | leads to the first part that the user may use | |
| `/admin/users`                   | `admin-users`, for admins and superadmins | `after` |
| `/admin/users/new`               | `admin-new-user`, for admins and superadmins | |
| `/admin/users/{id}`              | `admin-user`, for admins and superadmins | |
| `/admin/connections`             | `admin-connections`, for admins and superadmins | `after`, and `owner`, the id of a user |
| `/admin/audit`                   | `admin-audit`, for superadmins | `after` |
| `/admin/settings`                | `system-settings`, for superadmins | |
| `/a/{account}/home`              | `timeline`            | `until`, `since` |
| `/a/{account}/local`             | `timeline`            | `until`, `since` |
| `/a/{account}/social`            | `timeline`            | `until`, `since` |
| `/a/{account}/global`            | `timeline`            | `until`, `since` |
| `/a/{account}/tags/{hashtag}`    | `hashtag`             | `until`, `since` |
| `/a/{account}/notes/{id}`        | `note`                | `after`, for more replies |
| `/a/{account}/users/{acct}`      | `user-profile`        | `until`, `since` |
| `/a/{account}/users/{acct}/with-replies` | `user-profile` | `until`, `since` |
| `/a/{account}/notes/{id}/reactions` | `note-reactions` | `reaction`, `after` |
| `/a/{account}/users/{acct}/followers` | `user-list`      | `after`    |
| `/a/{account}/users/{acct}/following` | `user-list`      | `after`    |
| `/a/{account}/follow-requests`   | `follow-requests`     | `after`    |
| `/a/{account}/notifications`     | `notifications`       | `until`, `since` |
| `/a/{account}/compose`           | `compose`             | `reply`, `quote` |
| `/a/{account}/scheduled`         | `scheduled`           |            |
| `/a/{account}/scheduled/{id}`    | `edit-scheduled`      |            |
| `/*`                             | `not-found`, for any other path | |

`{acct}` is a user as `bob`, or `bob@host` for one of another server.

## Data

The fields of `data`, by the name of the page:

| Page                  | Fields                                         |
|-----------------------|------------------------------------------------|
| `front`               | none                                           |
| `start`               | `open` (boolean): new accounts can be connected |
| `columns`             | `layout` ([ColumnLayout](columns.md#columnlayout)) |
| `login`               | `next` (string): where to go after the login, always a path of mikao |
| `account-settings`    | `name` (string) of the user, `totp` ([TOTP](#totp)), `sessions` (list of [Session](#session)), the last used first |
| `system-settings`     | `settings` (list of [Setting](#setting))       |
| `admin-users`         | `users` (page of [User](admin.md#user)), `first` |
| `admin-new-user`      | `roles` (list of string) that the reader may give |
| `admin-user`          | `user` ([User](admin.md#user)), `self` (boolean) if that is the reader. What the reader may do: `manage`, `resetPassword`, `disableTotp` (boolean), and `roles` (list of string), the other ones to give |
| `admin-audit`         | `entries` (page of [AuditEntry](admin.md#auditentry)), `first` |
| `connection-settings` | `connections` (list of [Connection](connections.md#connection)), `next`, `open` (boolean): new accounts can be connected, `limitReached` (number or null): how many the user may have, if there is no room for more |
| `miauth-return`       | `user` (string): who is logged in, or empty    |
| `admin-connections`   | `owner` ([Owner](connections.md#owner) or null) if only one was asked for, `connections` (list of [ManagedConnection](#managedconnection)), `next` |
| `timeline`            | `name` (string), `notes` ([NotePage](reading.md#notepage)), `first` |
| `hashtag`             | `hashtag` (string): its name without the sign before it, `notes` ([NotePage](reading.md#notepage)), `first` |
| `note`                | `thread` ([Thread](reading.md#thread)), `first` |
| `user-profile`        | `profile` ([Profile](following.md#profile)), `notes` ([NotePage](reading.md#notepage)), `withReplies` (boolean), `first` |
| `note-reactions`      | `note` ([Note](reading.md#note)), `reaction` (string): that of the users, or empty for all, `users` (page of [UserReaction](reading.md#userreaction)), `first` |
| `user-list`           | `profile` ([Profile](following.md#profile)), `list` (string, followers or following), `users` (page of [ListedUser](following.md#listeduser)), `hidden` (boolean): the user hides the list, `first` |
| `follow-requests`     | `requests` (page of [FollowRequest](following.md#followrequest)), `first` |
| `notifications`       | `notifications` ([NotificationPage](notifications.md#notificationpage)), `first` |
| `compose`             | `composer` ([Composer](writing.md#composer))   |
| `scheduled`           | `posts` ([ScheduledPosts](scheduled.md#scheduledposts)) |
| `edit-scheduled`      | `post` ([ScheduledPost](scheduled.md#scheduledpost)), `composer` ([Composer](writing.md#composer) or null) if it can be changed, `gone` (boolean): the note that it replies to or quotes cannot be read any more, `all` (boolean): whether to change all that were scheduled together, as ?all in the path says |
| `account-unusable`    | `account` ([Account](#account)), `disabledBy` (string or null): the owner or an administrator, or null if the access token is what is wrong |
| `server-problem`      | `code`, `message` (string) as in an [error](README.md#errors), `retryAt` (time or null): when the server allows it again |
| `not-found`           | none                                           |
| `server-error`        | none                                           |

`first` (boolean) says whether a list begins with this part, and `next`
is as in a [Page](README.md#page).

## Types

### View

| Field      | Type                        | Meaning                       |
|------------|-----------------------------|-------------------------------|
| `theme`    | string                      | from the cookie `theme`. One of `system`, `light` and `dark` |
| `user`     | [Reader](#reader) or null   | who is logged in              |
| `page`     | [PageData](#pagedata)       |                               |
| `account`  | [Account](#account) or null | whose page it is, if it is one's |
| `accounts` | list of [Account](#account) | all of the user, the oldest first, 200 at most |
| `advanced` | boolean, optional | the browser has the cookie `mode=advanced`, which stands for advanced mode |

### PageData

| Field  | Type   | Meaning                                                |
|--------|--------|--------------------------------------------------------|
| `name` | string | which page it is                                       |
| `data` | object | its [data](#data)                                      |

### Reader

| Field            | Type                                  | Meaning     |
|------------------|---------------------------------------|-------------|
| `name`           | string                                | of the user |
| `administration` | list of [AdminSection](#adminsection) | the parts of it that the user may use |

### AdminSection

| Field   | Type   | Meaning          |
|---------|--------|------------------|
| `path`  | string | of the page      |
| `label` | string | for people       |

### Account

A connection of the reader, in short.

| Field               | Type                    | Meaning                  |
|---------------------|-------------------------|--------------------------|
| `id`                | string                  | of the [connection](connections.md#connection) |
| `address`           | string                  | `<user>@<host>`, as in URLs |
| `userId`            | string                  | of the account on its server |
| `displayName`       | string                  | may be empty             |
| `avatarUrl`         | string                  | may be empty             |
| `scheduledProblems` | number                  | scheduled posts that wait for a decision of the user |
| `can`               | [Abilities](#abilities) | what mikao can do with the account |
| `lacks`             | list of string          | [permissions](connections.md#permissions) for which the server has to be asked for another approval |
| `state`             | string                  | One of `active`, `disabled` and `invalid` |

### Abilities

| Field           | Type           | Meaning                               |
|-----------------|----------------|---------------------------------------|
| `timelines`     | list of string | that the server has                   |
| `write`         | boolean        | posting, now or later, reacting, voting and deleting |
| `follow`        | boolean        | following, and answering requests     |
| `reactions`     | boolean        | one can react with any emoji, and not only with a heart |
| `namesRecipients` | boolean      | a note reaches only those whom it names; see [Mastodon servers](writing.md#mastodon-servers) |
| `votesTogether` | boolean        | one votes once in a poll, for all choices, and not in one's own |
| `sensitiveNotes` | boolean       | a note is marked as sensitive, and not each file |
| `keepsFiles`    | boolean        | a file stays if no note has it        |
| `markup`        | boolean        | Misskey's markup shows as what it stands for |
| `notifications` | boolean        |                                       |
| `followsMoved`  | boolean        | one can also follow a user who has moved |
| `live`          | boolean        | there is a [stream](stream.md)        |
| `tellsAll`      | boolean        | the stream tells of reactions, renotes and votes, and of what was read elsewhere, as they happen. Without it, mikao asks for them once a minute |
| `showsOnline`   | boolean        | others can see the account as online while there is a stream |
| `photosByName`  | boolean        | the server has the photo of a user under `/avatar/@<name>@<host>`; where not, see [photos](reading.md#get-apiv1accountsaccountphotos) |
| `homeEnds`      | boolean        | the server keeps only the newest part of the home timeline |
| `words`         | string         | whose words its users know. One of `notes` and `posts` |

### Session

| Field        | Type    | Meaning                                         |
|--------------|---------|-------------------------------------------------|
| `id`         | string  | to [end it](me.md#delete-apiv1mesessionsid)     |
| `current`    | boolean | the one of this request                         |
| `address`    | string  | from which it was used last                     |
| `userAgent`  | string  | likewise                                        |
| `createdAt`  | time    |                                                 |
| `lastUsedAt` | time    | can be some minutes late                        |

### TOTP

| Field           | Type    | Meaning                                      |
|-----------------|---------|----------------------------------------------|
| `on`            | boolean |                                              |
| `secretLost`    | boolean | codes of the app do not work any more, only recovery codes |
| `recoveryCodes` | number  | how many are left                            |

### Setting

| Field         | Type   | Meaning                                         |
|---------------|--------|-------------------------------------------------|
| `name`        | string |                                                 |
| `kind`        | string | One of `switch`, `servers` and `number`         |
| `title`       | string | for people                                      |
| `description` | string | for people                                      |
| `value`       | string | as [the operation](admin.md#put-apiv1adminsettingsname) takes it |

### ManagedConnection

| Field        | Type           | Meaning                                  |
|--------------|----------------|------------------------------------------|
| `id`         | string         |                                          |
| `own`        | boolean        | it belongs to the reader                 |
| `owner`      | string         | name of the user                         |
| `account`    | string         | `<user>@<host>`                          |
| `state`      | string         | One of `active`, `disabled` and `invalid` |
| `disabledBy` | string or null | One of `owner` and `administrator`       |
| `createdAt`  | time           |                                          |
| `checkedAt`  | time           | when the server last described the account |
