# 9. Command line

`mikao` does everything the web interface does, for whoever runs the
server. It needs the database credentials and the encryption key, so
access to it is full control of the installation; the operating system
decides who has it. It asks for no login.

    mikao bootstrap <name>          create the first superadmin
    mikao migrate                   update the database schema
    mikao serve                     run the web server
    mikao healthcheck               ask the web server whether it answers
    mikao user ...                  manage users: list, show, create,
                                    rename, disable, enable, delete,
                                    set-role, reset-password,
                                    disable-totp
    mikao account ...               manage connected accounts: list, show,
                                    add, check, set-key, enable, disable,
                                    remove
    mikao key ...                   manage the keys that encrypt access
                                    tokens and the secrets of apps:
                                    create, add, rotate, list, abandon
    mikao settings ...              system settings: list, get, set, reset
    mikao audit list                read the audit log
    mikao timeline <name>           show the home, local, social or global
                                    timeline of an account
    mikao note show <id>            show a note, what it replies to and
                                    the replies
    mikao note post, reply <id>, quote <id>
                                    write a note, with files or a poll
    mikao note renote <id>, delete <id>
                                    pass on a note; delete one, or take
                                    back a renote
    mikao note react <id>, unreact <id>, vote <id>
                                    react to a note, vote in its poll
    mikao profile ...               read users: show, notes, followers,
                                    following
    mikao follow <user>             follow a user, or ask to
    mikao unfollow <user>           stop following a user, or take back
                                    the request
    mikao follow-requests ...       answer who asks to follow an account:
                                    list, accept, reject
    mikao notifications             show the notifications of an account;
                                    mark-read marks them as read
    mikao schedule post, reply <id>, quote <id>
                                    write a note for later
    mikao schedule ...              see to scheduled posts: list, show,
                                    edit, cancel, retry, resolve

- Commands that use an account name it with
  `--account <user>@<host>`, and with `--owner <name>` if several mikao
  users have connected it. There is no default account.
- Unlike administrators in the web interface, the command line can read
  and post through any connection. The audit log records each use with
  the operating system user.
- Commands that write name the account in their result and in the errors of
  its server. The audit log has no text of a note.
- The text of a note is an argument, or `-` for standard input. Files are
  uploaded once nothing else is wrong.
- `mikao schedule` takes a time with its offset, `2026-12-31T18:00+09:00`.
  Without one, the time zone of the system counts, which in a container is
  mostly UTC. The command then prints on standard error how it took the
  time, and refuses one that does not exist or exists twice. "mikao serve"
  sends the posts.
- `schedule resolve <id> posted` and `not-posted` say what became of a post
  of which mikao does not know it. `schedule edit` changes only what it is
  given.
- `--follow` on `timeline` and `notifications` prints new entries as they
  arrive, the oldest first. With `--since`, a timeline begins after that
  note. It connects again by itself and prints what it has missed. If that
  is too much, it says on standard error that some are left out, with
  `--json` too. It ends when the account cannot be used any more. The audit
  log has one entry for all of it. Meanwhile, others can see the account as
  online (section 5).

With an account on a Mastodon server, commands do not write notes so far, and
nothing follows with `--follow`. These end with the exit code 4 and ask the server
nothing, as do those that need another approval; `account show` says what a
connection lacks, and `account set-key` gets it. `notifications` says on standard
error how many the server holds back, and `mark-read` moves the marker of the
account, which other programs share. Texts are printed without
their markup, with the address of each link. What a filter of the account
covers shows with `note show`, and of what it hides there is a line in the
thread. Hints on standard error say that a server is still putting a timeline
together, or that a home timeline goes back no further.

In the commands that use an account, `<user>` is a user of its server: a
name, or `<name>@<host>` for one of another server than the account's.

Elsewhere, a user is one of mikao, given by name or id. An id has 36
characters and a name at most 32, so one is never taken for the other.
`mikao account` takes the connection as its argument, as `<user>@<host>`
or by id, and `--owner` as above. If several users have connected the
account and none is named, that is an error.

`mikao user disable-totp` turns the second login step of a user off, for
somebody who has lost their app and the recovery codes. For the last
superadmin it is the only way. `user list` and `user show` say who has a
second step, and `key list` how many of them need each key.

`mikao settings set` takes a list of servers as several arguments and
replaces the whole list. An empty value is refused, as it may come from a
variable that is not set; `any` allows every server. In JSON, that is an
empty list.

Commands need the same `MIKAO_REDIS_URL` as the server. Without it, or if
Redis is down, they work, but a change they make to an account may show
in the web interface only when what it has cached expires (section 5).

## Who acts

The audit log names the operating system user the process runs as, and
in parentheses who is behind it, if the environment says so
([decision](decisions/2026-12-28-command-line-actor.md)):

| Run                                        | Recorded          |
|--------------------------------------------|-------------------|
| by alice                                   | `alice`           |
| by alice with sudo                         | `root (alice)`    |
| with `docker exec`                         | `nonroot`         |
| with `docker exec -e MIKAO_OPERATOR=alice` | `nonroot (alice)` |
| under an id without a passwd entry         | `uid 1000`        |

Only the part before the parentheses comes from the kernel, and in a
container it is about the container's users, not the host's.
`MIKAO_OPERATOR` goes before `SUDO_USER`. Anybody can set either, so they
help to remember and prove nothing.

## Secrets

- Access tokens are read like passwords.
- For an account on a Mastodon server, `mikao account add` and `set-key` print
  the page on which to approve mikao, and ask for the code that the server
  shows then. They wait for it on standard input meanwhile.
- A secret is typed twice on the terminal, which does not show it. A code of a
  Mastodon server is typed once. If
  standard input is no terminal, the secret is all it holds, on one
  line. With `docker exec`, the first needs `-it` and the second `-i`.
- It is never taken from arguments or the environment, which others may
  see.
- `--generate-password` makes a password and prints it once, after the
  change was made.

## Output

- Results go to standard output; questions, hints and errors to standard
  error. People get aligned columns, with times in the system's time
  zone.
- `--json` prints the data the JSON API returns, from the types in
  `internal/api`. Fields may be added there, but not renamed or removed.
- A list is printed one page at a time (`--limit`, `--after`). If there
  is more, a hint tells how to continue; in JSON, `next` is the value for
  `--after`, or null.
- With `--follow --json`, each entry is an object on a line of its own.
- Timelines go to older notes with `--after` and to newer ones with
  `--since`, which JSON has as `next` and `newer`. `note show` continues
  the replies with `--after`.
- Notes are printed as text, each with a line that says who wrote it and
  when, and all else indented below it. No text can thus pass for another
  note. A timeline leaves out what is behind a content warning.
- `notifications` never marks anything as read. `notifications mark-read`
  marks all, as Misskey can do no less. With an account on a Mastodon server,
  what arrives at the same time stays unread. With `--seen <id>` it exits with 4
  and marks nothing if there are newer ones than that; `newest` in the
  JSON of the first page is the value for it. It prints those that arrived
  at the same time.
- Control characters and invisible ones, such as those that change the
  direction of text, are printed as `\u001b` or the like. Otherwise a
  name could take control of the terminal. In JSON this is part of the
  format, so programs read the original text.
- What strangers wrote in a profile is indented below a title, so that it
  cannot pass for what mikao says.
- `user delete`, `account remove`, `key abandon`, `note delete`,
  `schedule cancel` and `unfollow` ask for confirmation. Without a terminal they need `--yes`.
- `follow` and `unfollow` print how the account and the user stand
  afterwards. In JSON, `profile` is null if that could not be read, though
  the change was made.
- `account add`, `set-key` and `remove` say on standard error if the server
  does not let mikao revoke keys, before they ask for a token or for
  confirmation.
- If a key could not be revoked on its server, the command still
  succeeds. It says so on standard error, and in JSON in `keyRevoked`,
  `oldKeyRevoked` or `unrevokedAccounts`. `account check` succeeds as
  well if the server refuses the key; the state is `invalid` then.

## Exit codes

| Code | Meaning |
|------|---------|
| 0    | Done. That includes Ctrl-C during `--follow`, which is how it is meant to end. |
| 1    | Failure, such as a database that cannot be reached. |
| 2    | The command line, or a value in it or in the input, is not valid. |
| 3    | What the command names does not exist. |
| 4    | Refused: not allowed, a name that is taken, the last superadmin, a limit or a missing permission on a server, something that is not possible yet with the account, or a question not answered with yes. Nothing was changed. |
| 5    | A server gave no clear answer. It may have been done or not; look before trying again, as a note could be posted twice. |
| 130  | Interrupted by a signal. A change may have been made if that came at its very end. |

`cmd/mikao/errors.go` holds the codes and what is said about each error
of the service.
