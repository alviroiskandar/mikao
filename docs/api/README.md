# JSON API

This is the API that mikao's own pages use. It is private:

- It is made for these pages, and has just what they need. Some things
  can only be read as the [data of a page](pages.md).
- There are no tokens for programs. A client logs in with a name and a
  password, as a browser does.
- It may change with every release, without notice. Browser and server
  are always of the same version, so nothing has to stay as it is.

For scripts, use the [command line](../cli/README.md) with `--json`. The
names of its fields stay. Use this reference to change mikao, or to find
out what a page does.

| File                                 | What is in it                       |
|--------------------------------------|-------------------------------------|
| [me.md](me.md)                       | logging in, one's password, second login step and sessions |
| [columns.md](columns.md)             | the columns of advanced mode        |
| [connections.md](connections.md)     | connecting accounts and managing them |
| [reading.md](reading.md)             | timelines, replies, notes of a user |
| [writing.md](writing.md)             | posting, renoting, reacting, voting, deleting |
| [uploads.md](uploads.md)             | files for notes                     |
| [scheduled.md](scheduled.md)         | posts for later                     |
| [crossposts.md](crossposts.md)       | one post with several accounts, saved choices of accounts |
| [following.md](following.md)         | followers, following, follow requests |
| [notifications.md](notifications.md) | notifications and the numbers of unread ones |
| [admin.md](admin.md)                 | users, connections of others, audit log, system settings |
| [stream.md](stream.md)               | the WebSocket that tells what happens |
| [pages.md](pages.md)                 | the data of every page              |

The [design](../design/06-web.md) has the reasons.

## A session from start to end

This script logs in, asks for something and logs out. It needs bash,
curl and jq. The password is neither in the arguments of a command,
which other users of the computer can see, nor in the history of the
shell. The cookie opens every connected account until it expires, so
only its owner can read it, and it is gone at the end.

```bash
#!/bin/bash
set -euo pipefail
umask 077
mikao=https://mikao.example
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

# call <method> <path>; reads a JSON body from standard input for "-"
call() {
    local body=()
    [ "${3:-}" != - ] || body=(--header 'Content-Type: application/json' --data-binary @-)
    curl --silent --show-error --fail-with-body \
        --cookie "$dir/cookies" --cookie-jar "$dir/cookies" \
        --request "$1" "${body[@]}" "$mikao/api/v1$2"
}

read -rp 'Name: ' name
IFS= read -rsp 'Password: ' password; echo >&2
read -rp 'Code, if you have a second login step: ' code

# printf is part of the shell, so its arguments are not seen elsewhere.
printf '%s\n' "$name" "$password" "$code" |
    jq --null-input --raw-input '[inputs] | {name: .[0], password: .[1], code: .[2]}' |
    call POST /login -

call GET /me/unread-notifications

call POST /logout
```

The answer:

```json
{
  "accounts": [
    {
      "id": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
      "account": "alice@misskey.example", "unread": 1,
      "followRequests": false
    }
  ]
}
```

## Logging in

[`POST /api/v1/login`](me.md#post-apiv1login) takes the name and the
password. If the user has a second login step, the answer is 403 with
the code `code_required`. Then send the same request again, with the
`code` from the app or a recovery code besides the name and the
password. Nothing is remembered in between.

The answer sets two cookies. Both are `Secure`, `HttpOnly` and
`SameSite=Lax`, and their names begin with `__Host-`. Clients send them
over HTTPS only. Many make an exception for `localhost` and `127.0.0.1`,
which development uses.

| Cookie                 | What it is                                     | Kept for |
|------------------------|------------------------------------------------|----------|
| `__Host-mikao-session` | the session. Whoever has it can do all that the user can, but for what takes the password | 30 days |
| `__Host-mikao-browser` | marks a browser in which the user has logged in, so that failed logins elsewhere do not lock it out. It opens nothing | 90 days |

A session ends

- 30 days after the login, however much it is used,
- after 7 days without use. A request with the cookie is a use, and so
  is an open [stream](stream.md),
- with [`POST /api/v1/logout`](me.md#post-apiv1logout), or when the user
  [ends it](me.md#delete-apiv1mesessionsid) from another one,
- when the user's password or role changes, when the second login step
  is turned on or off, and when the user is disabled or deleted,
- as the one unused for longest, when the user logs in with 50 others
  open.

Operations that change one's own password or second login step answer
with a new cookie for the session in use, so the client stays logged in.
All other sessions of the user end.

Without a valid session, operations answer 401 `not_logged_in`. The
status 401 has no other meaning. A wrong password is 403.

## Requests

- Send a body as JSON, in UTF-8, with `Content-Type: application/json`.
  An [upload](uploads.md) is the only exception. Fields that mikao does
  not know are ignored, and missing ones are empty, `false` or 0 unless
  the operation says otherwise.
- `GET` changes nothing. `HEAD` is not supported, and answers 404. So
  does a method that a path does not have.
- The bodies of answers are JSON too. An answer with the status 204 has
  none.
- Answers are never cached: they have `Cache-Control: no-store`.

### Requests from other sites

mikao refuses requests with the status 403 and the code `cross_origin`
that another site has a browser send. This holds for all methods but
`GET` and `HEAD`, and for opening a WebSocket. What counts is

1. `Sec-Fetch-Site`, which browsers send. It has to be `same-origin` or
   `none`.
2. Without it, `Origin`. Its host has to be the one of the request.
3. In any case, an `Origin` that is `MIKAO_ORIGIN` is accepted.

A client that is no browser sends neither header, and is let through.
There is no other token against forged requests.

One group of operations needs an `Origin`: those that [begin an
approval](connections.md#post-apiv1memiauth), if `MIKAO_ORIGIN` is not
set. mikao would not know otherwise where the server should send the
browser back to.

### Limits

| What                          | Limit      | Beyond it                       |
|-------------------------------|------------|---------------------------------|
| JSON body                     | 64 KiB     | 413 `too_large`                 |
| sending it                    | 10 seconds | 400 `malformed`                 |
| an operation                  | 30 seconds | 503 `busy`, or `server_unavailable` if a server was too slow |
| posting or renoting a note    | about 1 minute, also if the client has gone | see [Posting once](writing.md#posting-once) |
| an upload                     | 30 minutes, and 30 seconds without any data | see [uploads](uploads.md) |

A user has 16 calls to servers at the same time, over all accounts.
Further ones wait within the 30 seconds.

## Accounts in URLs

`{account}` stands for one of the user's own connected accounts, as
`<user>@<host>`: `/api/v1/accounts/alice@misskey.example/notifications`.
Other spellings work too, with capitals, percent-encoding, or a host in
Unicode.

- Somebody else's account answers 404 `not_found`, just like one that
  nobody has connected. That holds for administrators as well.
- Two users can have connected the same account. If the browser has
  changed hands since the page was loaded, the same URL means the
  connection of the other user. So every operation of an account but
  `GET` takes the header `Mikao-Connection` with the `id` of the
  [connection](connections.md#connection) that the page shows. If it is
  missing or not the one of the URL, the error is `other_connection`, and
  nothing is changed. With `GET` the header may be left out. The
  [stream](stream.md) has the id in its URL.
- An operation that needs the server of the account is refused if the
  connection is disabled or its access token is not valid any more; see
  [below](#connections-and-their-servers).

Ids of notes, users, files and notifications belong to the server of the
account. They mean nothing on another one.

## Values

- **Times** are strings as in RFC 3339, such as
  `2026-12-29T02:24:02.153Z`. mikao answers in UTC, with up to nine
  digits after the second. It takes any offset.
- **Ids** are strings. Those of mikao's users, sessions, connections,
  scheduled posts and entries of the audit log are UUIDs. Those of
  servers have up to 128 letters and digits, and no order that a client
  could rely on.
- **null** means that there is none, or that it is not known; the field
  says which. Lists and maps are never null, but empty.
- Fields that are called *optional* are left out where they do not
  apply. All others are always there.
- Names, texts and URLs from servers were written by strangers.

The tables of this reference call the types string, number, boolean,
time, *list of*, and *map of*, whose keys are strings.

## Paging

Long lists come in parts. The answer says how to go on, and the value
goes unchanged into the next request:

| List                                    | Field    | Goes into the parameter |
|-----------------------------------------|----------|-------------------------|
| notes, the older ones                   | `next`   | `until`                 |
| notes, the newer ones                   | `newer`  | `since`                 |
| notifications, the older ones           | `next`   | `until`                 |
| notifications, the newer ones           | `newest` | `since`                 |
| replies, followers, follow requests     | `next`   | `after`                 |
| users of mikao, connections, audit log  | `next`   | `after`                 |

- `next` is null on the last part. As long as it is not, go on: a part
  can have fewer entries than usual, or none, and still not be the last.
- `until` and `since` cannot be combined.
- Lists of an account have 30 entries, and replies 20. Only the lists of
  [users](admin.md#get-apiv1adminusers) and the [audit
  log](admin.md#get-apiv1adminaudit) take a `limit`, from 1 to 200. It
  is 50 by default.

### Page

A part of a list of users, of follow requests or of the audit log. Notes
have a [NotePage](reading.md#notepage), and notifications a
[NotificationPage](notifications.md#notificationpage).

| Field   | Type           | Meaning                                       |
|---------|----------------|-----------------------------------------------|
| `items` | list           | the entries                                   |
| `next`  | string or null | asks for the next part, as `after`            |

## Errors

An error has a status from 400 on and this body:

```json
{
  "error": {
    "code": "invalid",
    "message": "The password must have at least 15 characters.",
    "field": "password"
  }
}
```

- `code` is for programs, and keeps its meaning. The tables below have
  all of them.
- `message` is a sentence for people, in English. It can change.
- `field` names the input to blame. Only the code `invalid` has it. In
  the content of a note it is the part, such as `files`, and not the
  exact name of the field in JSON.
- `to` is a path of mikao. Only the code `load_document` has it.

An answer without such a body does not come from mikao, but from a proxy
in front of it.

429 has the header `Retry-After` with the number of seconds to wait.
mikao never answers 502 or 504, as some proxies replace such answers. If
a server fails, the status is 503.

### General

| Code               | Status | Meaning                                      |
|--------------------|--------|----------------------------------------------|
| `not_logged_in`    | 401    | there is no valid session                    |
| `not_allowed`      | 403    | the user's role does not allow this          |
| `cross_origin`     | 403    | the request [comes from another site](#requests-from-other-sites) |
| `not_found`        | 404    | there is no such thing, or the user may not know of it |
| `invalid`          | 422    | a value is not acceptable; `field` and `message` say which and why |
| `malformed`        | 400    | the body is not JSON, a field has the wrong type, or it took too long |
| `media_type`       | 415    | the body has the wrong `Content-Type`        |
| `too_large`        | 413    | the body is too large                        |
| `busy`             | 503    | mikao has too much to do, or needed too long. Try again in a moment |
| `internal`         | 500    | mikao failed. Its log says why               |
| `load_document`    | 409    | only for the [data of a page](pages.md): load `/<path>` as a document, as it leads to another page, which is at `to` |
| `upgrade_required` | 426    | the [stream](stream.md) was not opened as a WebSocket |

### Passwords and codes

| Code             | Status | Meaning                                        |
|------------------|--------|------------------------------------------------|
| `wrong_login`    | 403    | the name or the password is wrong, or the user is disabled |
| `wrong_password` | 403    | the current password is wrong                  |
| `code_required`  | 403    | the password is right, and a `code` is needed as well |
| `wrong_code`     | 403    | the code is wrong, or was used before          |
| `throttled`      | 429    | there were too many wrong passwords or codes   |
| `totp_on`        | 409    | the second login step is on already            |
| `totp_off`       | 409    | the second login step is off                   |

Wrong passwords and codes are counted for each user, address and
browser; the [design](../design/03-identity.md#throttling) has the
numbers. Once there are too many, right ones are refused too until
`Retry-After` is over. Attempts that are refused like this do not make
it longer.

### Users and settings

| Code              | Status | Meaning                                       |
|-------------------|--------|-----------------------------------------------|
| `name_taken`      | 409    | another user has this name, perhaps with other capitals |
| `last_superadmin` | 409    | nobody could administer mikao afterwards      |
| `setting_changed` | 409    | the setting does not have the value any more that was `seen` |
| `columns_changed` | 409    | the columns have another `version` by now     |

### Connecting accounts

| Code                   | Status | Meaning                                  |
|------------------------|--------|------------------------------------------|
| `connections_closed`   | 403    | the settings allow no new connections    |
| `server_not_allowed`   | 403    | the settings do not allow this server    |
| `too_many_connections` | 409    | the user has as many as the settings allow |
| `already_connected`    | 409    | the user has connected this account already |
| `other_account`        | 409    | the access token is for another account than the connection |
| `server_lacks`         | 422    | the server is too old, or lacks what mikao needs |
| `origin_unknown`       | 400    | neither `MIKAO_ORIGIN` nor `Origin` says where mikao is |
| `miauth_ended`         | 409    | there is no such approval of this user, or not any more |
| `not_approved`         | 409    | the server knows of no approval          |

### Connections and their servers

Every operation of an account that needs its server can answer these.
The operations do not repeat them.

| Code                        | Status | Meaning                             |
|-----------------------------|--------|-------------------------------------|
| `other_connection`          | 409    | the header `Mikao-Connection` does not have the connection of the URL, or one of [several accounts](crossposts.md) is not the user's own. Nothing was changed |
| `connection_disabled`       | 409    | the user has disabled the connection |
| `disabled_by_administrator` | 403    | an administrator has, and only one can enable it |
| `key_refused`               | 409    | the server does not accept the access token any more. The connection needs [a new one](connections.md#put-apiv1accountsaccountkey) |
| `permission_missing`        | 403    | the access token does not allow this |
| `approval_needed`           | 403    | mikao did not ask for this permission when the account was connected. It takes [another approval](connections.md#post-apiv1accountsaccountmiauth) |
| `not_supported`             | 403    | mikao cannot do this with accounts on this kind of server |
| `rate_limited`              | 429    | the server allows no more of this for now |
| `not_found_on_server`       | 404    | the server has no such note, user or file, or does not show it |
| `server_refused`            | 409    | the server refused this for another reason |
| `account_suspended`         | 403    | the server has suspended the account |
| `account_deleted`           | 409    | the account does not exist any more |
| `account_moved`             | 409    | the account has moved, and cannot do this any more |
| `outcome_unknown`           | 503    | the server gave no clear answer to a change. It may have happened or not |
| `server_unavailable`        | 503    | the server cannot be reached, or fails |
| `server_not_found`          | 503    | there is no server of this name     |
| `server_not_public`         | 503    | its address is not a public one, so mikao does not connect to it |
| `server_not_possible`       | 503    | mikao cannot connect to it any more, for example as it has no HTTPS |
| `server_blocks`             | 503    | the server, or something in front of it, turns mikao away |
| `not_misskey`               | 503    | it does not answer like a server that mikao supports |

After `outcome_unknown`, look whether it has happened before you ask
again. The others mean that the server has not made the change that was
asked for.

### Reading

| Code              | Status | Meaning                                       |
|-------------------|--------|-----------------------------------------------|
| `timeline_off`    | 403    | the server, or a role of the account, turns this timeline off |
| `no_timeline`     | 404    | servers of this kind have no such timeline    |
| `user_unresolved` | 404    | the server cannot find this user of another server |
| `list_hidden`     | 403    | the user hides this list from the account     |

### Writing

| Code                 | Status | Meaning                                    |
|----------------------|--------|--------------------------------------------|
| `still_sending`      | 409    | the note with this `key` is just being posted |
| `key_used`           | 409    | another content was sent with this `key`   |
| `already_scheduled`  | 409    | the draft with this `key` was scheduled    |
| `note_hidden`        | 403    | the account may not read the other note    |
| `not_to_pass_on`     | 403    | the note may not be renoted or quoted      |
| `not_to_quote`       | 403    | the author does not let the account quote the note |
| `channel_only`       | 403    | the note may not leave its channel         |
| `local_notes_leave`  | 422    | the note is to stay on the server, but the server sends every note to others |
| `local_notes_unsure` | 422    | the same, but the server does not say whether it does |
| `not_own_note`       | 403    | somebody else has written the note         |
| `file_gone`          | 409    | a file is not on the server any more       |
| `file_not_ready`     | 409    | the server still works on a file. Nothing was sent; try again in a moment |
| `prohibited_words`   | 409    | the server does not allow some of the words |
| `too_many_mentions`  | 409    | the server does not allow so many mentions |
| `already_voted`      | 409    | the account has voted already              |
| `poll_ended`         | 409    | the poll has ended                         |

### Uploading

| Code              | Status | Meaning                                       |
|-------------------|--------|-----------------------------------------------|
| `length_required` | 411    | the request has no `Content-Length`           |
| `upload_broken`   | 400    | the body ended too early, or paused for too long |
| `file_too_large`  | 413    | the server does not allow files this large    |
| `file_refused`    | 409    | the server does not allow this file           |
| `drive_full`      | 409    | the drive of the account is full              |

### Several accounts

| Code            | Status | Meaning                                         |
|-----------------|--------|-------------------------------------------------|
| `too_many_sets` | 409    | the user has saved 20 choices of accounts       |

### Scheduled posts

| Code                  | Status | Meaning                                   |
|-----------------------|--------|-------------------------------------------|
| `files_expire`        | 422    | the server would have deleted a file by that time. Like `invalid`, with the field `time` |
| `too_many_scheduled`  | 409    | the user has 200 posts that wait or have failed |
| `scheduled_changed`   | 409    | the post has another `version` by now     |
| `scheduled_pending`   | 409    | it waits for its time, so this is not possible |
| `scheduled_sending`   | 409    | it is being sent at this moment           |
| `scheduled_posted`    | 409    | it was posted                             |
| `scheduled_failed`    | 409    | it has failed                             |
| `scheduled_unknown`   | 409    | nobody knows whether it was posted        |
| `scheduled_cancelled` | 409    | it was cancelled                          |

### Following

| Code                | Status | Meaning                                     |
|---------------------|--------|---------------------------------------------|
| `blocked`           | 403    | the user blocks the account. Also when replying |
| `blocking`          | 403    | the account blocks the user                 |
| `server_blocked`    | 403    | the account blocks the server of the user   |
| `user_moved`        | 409    | the user has moved, and can only be followed there |
| `follow_limit`      | 409    | most likely, the account follows as many as it may |
| `no_follow_request` | 404    | the user does not ask to follow the account |

## Reading this reference

Each operation has its method and path as heading. `{...}` stands for a
part of the path. Unless it says otherwise, everybody who is logged in
may call it, for their own accounts. Its errors are those that need an
explanation; the general ones can always come.

The examples were run with a server that imitates Misskey. `"..."`
stands in place of a secret in a request.

Tests in `internal/web/docs_test.go` compare all of this with the code:
paths, error codes, the fields of requests and answers, and the
examples. They do not know the parameters of a query and the headers.
The tables are written by hand, not generated. The comments in the code
are for those who change it, and leave out what a client has to know.
