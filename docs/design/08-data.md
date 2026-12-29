# 8. Data

## PostgreSQL

Everything that must survive: users, sessions, known browsers,
connections, scheduled posts, system settings and the audit log. Rows are identified by UUIDv7.

Whether a user has a second login step is a column of `users`. The secret
of the app and the recovery codes are in tables of their own, and a lost
secret does not turn the step off ([section 3](03-identity.md)).

The keys of posted notes are there for a week
([section 5](05-misskey-access.md)), with hashes of what was posted.

Choices of accounts that a user has saved are in `account_sets` and
`account_set_members`. They go with the user, and accounts leave them when
they are removed. A set says with how many it was saved, so that its owner
learns of that. It has no text or other settings.

The last 30 emoji that were used with a connection are in `recent_emojis`
([decision](decisions/2026-12-29-recent-emoji.md)).

`note_copies` says which notes of a user's accounts were posted together, by
their ids on the servers and nothing else, so that they can be deleted
together ([decision](decisions/2026-12-30-deleting-everywhere.md)). A row goes
with its note, if mikao deletes that, or with the connection.

MiAuth requests that are not completed are there too, for half an hour:
Redis may lose them, and the user would have to begin again.

How a user has arranged the columns of advanced mode
([section 6](06-web.md)) is one row of `column_layouts`, as JSON: it is always
read and written as a whole. It names connections by their ids and holds
nothing of Misskey, but the names of users whose profile has a column.

The tables whose names begin with `oauth_` are for Mastodon servers
([section 4](04-misskey-accounts.md)): the applications that mikao has
registered there, with their encrypted secrets; approvals that are not
completed; and reservations, which last for seconds. A connection says what
its server runs and which application got its token.

Misskey content is not stored. The exceptions are the user name, display
name and avatar URL of connected accounts, and scheduled posts until they
are posted or cancelled, with the names and descriptions of their files and
the names of their recipients. Deletions on Misskey therefore need no follow-up
here. Drafts are only in the browser
([section 6](06-web.md)), and files pass through without being stored.

`MIKAO_DATABASE_URL` names the server, user and database. The password
is given apart from it, in `MIKAO_DATABASE_PASSWORD` or in the file
named by `MIKAO_DATABASE_PASSWORD_FILE`; a URL that contains one is
refused. So the URL may appear in errors and logs, and the password is
kept in a type that prints as `[hidden]`.

`MIKAO_KEY_FILE` names the file with the keys that encrypt access tokens
and the secrets of authenticator apps and of applications at Mastodon servers (section 4). It is never in the database.

Migrations are SQL files run by goose through `mikao migrate`. They are
numbered in sequence, so two branches that add one collide visibly and
the later to merge renumbers its own. They only go forward: the way back
is a backup. `mikao serve` refuses to start on a schema it does not
match, whether older or newer. The first migration only checks that the
database uses UTF-8.

`mikao serve` removes ended sessions, expired browsers, old keys of notes,
and what is left of scheduled posts a week after they were posted or
cancelled, when it starts and every hour. Nothing depends on that: queries leave
out the first two, and what is remembered for longer does no harm.

### System settings

A setting is defined in `internal/service/settings.go`, with its name,
kind, default and description. The page and `mikao settings` show what is
defined there. To add one, define it, list it in `definitions` and
describe it in [Configuration](../admin/configuration.md#system-settings);
it needs no migration. A new kind also needs an input in
`web/src/pages/SystemSettings.tsx` and a form in `internal/api`.

- The table `settings` holds only values that differ from the default, as
  text.
- Names that mikao does not know are ignored and kept: another version
  may have stored them. So a setting must never be renamed, nor its name
  used again for something else.
- A known setting whose value cannot be read is an error and never counts
  as the default, which may allow more. `mikao settings reset` repairs
  it.
- Values are read in the transaction of the operation that needs them and
  not kept. A change, also one by the command line, thus applies to the
  next operation without a message to the server.
- A change can name the value it is based on, and is refused if somebody
  has changed the setting since. The page always does. The command line
  prints the value it has replaced.

### Queries

Queries are written in SQL in `internal/db/queries` and turned into Go
by sqlc: `make generate` after changing one or the schema. The type
`uuid` becomes the standard library's, whose `NewV7` makes the ids.

## Redis

Only what may be lost at any time: cached Misskey answers, login
throttling counters, and messages by which the command line tells the
server about a change, such as a disabled connection. The command line
uses the same cache as the server, so that each drops what the other has
made invalid.

The messages go through the channel `mikao:access`. Each has only the id of
a user, or 0 for all, and means that a session of theirs may have ended or a
connection may not be usable any more. Whoever holds a stream for that user
then asks the database, so a forged message does no harm. Messages can be
lost. So the server asks for all its streams whenever it has connected to
Redis anew, and for each every 30 seconds in any case. Redis sends messages
to all its databases, so installations that share one hear those of each
other, to no effect.

Whoever can read Redis sees the profiles that users have looked at in
the last minute, with the relation between the two, such as following,
blocking and muting. The names of the entries have the id of the
connection, which the database connects to a user. So Redis tells who
has just used mikao and whom they looked at. It has how many
notifications an account has not read and whether there are follow
requests, but never the notifications, notes,
access tokens or session tokens. The login counters show the
network addresses from which wrong passwords came. Whoever can write to
it can also change what users see in profiles. It must be reachable by
mikao only.

A connection has at most 64 entries of each kind of answer, of 32 KiB
each, so that a server that answers with nonsense cannot fill Redis. The
setting `connections-per-user` thus also limits what a user can have
there. A full Redis drops login counters too, but those in memory
remain.

If Redis is down, mikao works without the cached profiles, and open streams
notice after up to 30 seconds what another process has ended. Login
failures are always counted in memory too, and the higher count is used,
so neither the loss of Redis nor a restart of mikao alone forgets any.
Commands get half a second. After several failures only one request
every few seconds tries Redis, like with the renderer.

`MIKAO_REDIS_URL` names the server, and may be left out to do without.
The password is given apart from it, like that of PostgreSQL, in
`MIKAO_REDIS_PASSWORD` or `MIKAO_REDIS_PASSWORD_FILE`.
