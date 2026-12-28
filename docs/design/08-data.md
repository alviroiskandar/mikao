# 8. Data

## PostgreSQL

Everything that must survive: users, sessions, connections, scheduled
posts, system settings and the audit log. Rows are identified by UUIDv7.

Misskey content is not stored. The exceptions are the user name, display
name and avatar URL of connected accounts, and the text of posts that
are still scheduled. Deletions on Misskey therefore need no follow-up
here.

`MIKAO_DATABASE_URL` names the server, user and database. The password
is given apart from it, in `MIKAO_DATABASE_PASSWORD` or in the file
named by `MIKAO_DATABASE_PASSWORD_FILE`; a URL that contains one is
refused. So the URL may appear in errors and logs, and the password is
kept in a type that prints as `[hidden]`.

Migrations are SQL files run by goose through `mikao migrate`. `mikao
serve` refuses to start on a schema it does not match. Queries are
written in SQL and turned into Go by sqlc.

## Redis

Only what may be lost at any time: cached Misskey answers, login
throttling counters, and messages by which the command line tells the
server about a change, such as a disabled connection. The server also
rereads that state periodically, since such a message can be lost.

If Redis is down, mikao works without its cache and counts login
failures in memory.
