# 9. Command line

`mikao` does everything the web interface does, for whoever runs the
server. This section has its design and the reasons. How to use it is in
the [guide](../cli/README.md), and every command with its options in the
[reference](../cli/reference.md).

It needs the database credentials and the encryption key, so access to
it is full control of the installation; the operating system decides who
has it. It asks for no login, which could be bypassed with the
credentials.

The commands call the operations of `internal/service`, like the web
server does.

## Commands

- A command that uses an account names it with `--account`, and with
  `--owner` if several mikao users have connected it. There is no
  default account. `mikao account` takes the connection as its argument.
  If several users have connected the account and none is named, that is
  an error.
- In the commands that use an account, `<user>` is a user of its server.
  Elsewhere, a user is one of mikao, given by name or id. An id has 36
  characters and a name at most 32, so one is never taken for the other.
- Unlike administrators in the web interface, the command line can read
  and post through any connection. The audit log records each use with
  the operating system user, but has no text of a note.
- Commands about notes and scheduled posts that change something name
  the account in their result and in the errors of its server.
- `mikao crosspost` takes several accounts, by repeating `--account` or with
  the `--set` that a user has saved. They must belong to one user. Nobody sees
  a choice there before it is used, so a set that has lost accounts is refused.
- Files are uploaded once nothing else is wrong, as they stay in the
  drive if the note is not posted. A Mastodon server deletes them after a
  day.
- A time without an offset is taken in the time zone of the system,
  which in a container is mostly UTC. The command therefore prints how
  it took the time, and refuses one that does not exist or exists twice.
- `mikao settings set` replaces a list of servers as a whole. An empty
  value is refused, as it may come from a variable that is not set;
  `any` allows every server. In JSON, that is an empty list.
- `mikao user disable-totp` turns the second login step of a user off,
  for somebody who has lost their app and the recovery codes. For the
  last superadmin it is the only way. `user list` and `user show` say
  who has a second step, and `key list` how many of them need each key.
- Commands need the same `MIKAO_REDIS_URL` as the server. Without it, or
  if Redis is down, they work, but a change they make to an account may
  show in the web interface only when what it has cached expires
  ([section 5](05-misskey-access.md)).

`--follow` on `timeline` and `notifications` prints new entries as they
arrive.

- It connects again by itself and prints what it has missed. If that is
  too much, it says on standard error that some are left out, with
  `--json` too, as a program cannot tell from the entries.
- It ends when the account cannot be used any more.
- The audit log has one entry for all of it.
- While there is no stream, it asks once a minute.
- Meanwhile, others can see the account as online, on a Misskey server
  ([section 5](05-misskey-access.md)).

### Mastodon

With an account on a Mastodon server, commands that need another
approval end with the exit code 4 and ask the server nothing.
`account show` says what a connection lacks, and `account set-key` gets
it.

- A new post, a reply or a quote takes its visibility, its language and
  the mark for its files from the settings of the account, unless the
  command says otherwise
  ([decision](decisions/2026-12-29-names-and-defaults.md)). The settings
  are not shown beforehand, but what was posted is printed.
- A reply names the author of the other post and those whom that one
  names. Nobody would be told of it otherwise.
- `vote` takes several choices, and `react` needs no reaction.
- Results, and errors in mikao's own words, speak of posts and boosts.
- `notifications` says on standard error how many the server holds back.
- `mark-read` moves the marker of the account, which other programs
  share.
- Texts are printed without their markup, with the address of each link.
- What a filter of the account covers shows with `note show`, and of
  what it hides there is a line in the thread.
- Hints on standard error say that a server is still putting a timeline
  together, or that a home timeline goes back no further.

## Who acts

The audit log names the operating system user the process runs as, and
in parentheses who is behind it, if the environment says so
([decision](decisions/2026-12-28-command-line-actor.md),
[examples](../cli/README.md#your-name-in-the-audit-log)). Only the part
before the parentheses comes from the kernel, and in a container it is
about the container's users, not the host's. A user without a passwd
entry is recorded by number. `MIKAO_OPERATOR` goes before `SUDO_USER`.
Anybody can set either, so they help to remember and prove nothing.

## Secrets

- A secret is never taken from arguments or the environment, which
  others may see. Access tokens are read like passwords.
- It is typed twice on the terminal, which does not show it. If standard
  input is no terminal, the secret is all it holds, on one line.
- For an account on a Mastodon server, `mikao account add` and `set-key`
  print the page on which to approve mikao, and wait for the code on
  standard input meanwhile. It is typed once: a mistake does no harm, as
  the server refuses the code.
- `--generate-password` prints the password once, after the change was
  made.
- `account add`, `set-key` and `remove` say on standard error if the
  server does not let mikao revoke keys, before they ask for a token or
  for confirmation.

## Output

- Results go to standard output; questions, hints and errors to standard
  error. People get aligned columns, with times in the system's time
  zone.
- `--json` prints the data the JSON API returns, from the types in
  `internal/api`. Fields may be added there, but not renamed or removed.
- A list is printed one page at a time. If there is more, a hint tells
  how to continue; JSON has it as a field
  ([long lists](../cli/scripts.md#long-lists)).
- With `--follow --json`, each entry is an object on a line of its own.
- Notes are printed as text, each with a line that says who wrote it and
  when, and all else indented below it. No text can thus pass for
  another note. What strangers wrote in a profile is indented below a
  title, so that it cannot pass for what mikao says.
- A timeline leaves out what is behind a content warning.
- Control characters and invisible ones, such as those that change the
  direction of text, are printed as `\u001b` or the like. Otherwise a
  name could take control of the terminal. In JSON this is part of the
  format, so programs read the original text.
- `notifications` never marks anything as read.
  `notifications mark-read` marks all, as Misskey can do no less. With
  `--seen <id>` it marks nothing if there are newer ones than that. It
  prints those that arrived at the same time; on a Mastodon server these
  stay unread.
- `user delete`, `account remove`, `key abandon`, `note delete`,
  `schedule cancel` and `unfollow` ask for confirmation. Without a
  terminal they need `--yes`.
- `follow` and `unfollow` print how the account and the user stand
  afterwards. In JSON, `profile` is null if that could not be read,
  though the change was made.
- If a key could not be revoked on its server, the command still
  succeeds, as the change in mikao was made. It says so on standard
  error, and in JSON in `keyRevoked`, `oldKeyRevoked` or
  `unrevokedAccounts`. `account check` succeeds as well if the server
  refuses the key; the state is `invalid` then.

## Exit codes

Scripts rely on the [exit codes](../cli/scripts.md#exit-codes).
`cmd/mikao/errors.go` holds them and what is said about each error of
the service.

- Whether something was done decides about the code, since a note could
  be posted twice by somebody who tries again. So "no clear answer", 5,
  is apart from refusals, 4, after which nothing was changed. It also
  goes before an interruption, 130, that may have been its cause.
- With several accounts, 5 goes first if of any it is not known whether it
  has posted. 7 means that some have, and the others surely not: neither 4,
  which promises that nothing was done, nor 0 would be true. The output names
  each account with its outcome. If it cannot be printed, the message with 6
  still names those that have not posted.
- Ctrl-C during `--follow` ends with 0, as that is how it is meant to
  end.

## Documentation

A test runs every command with `--help` and compares the output with the
reference, so the two cannot differ. Another one parses the examples of
the guide against the commands and their options, without running them.
`make cli-reference` writes the reference.
