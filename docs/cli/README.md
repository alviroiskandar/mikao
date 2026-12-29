# The command line tool

`mikao` does everything the web interface does, from a terminal or a
script. This page says how to run it and how to connect accounts.

- [Notes, timelines and follows](notes.md): reading, writing, scheduling
  and following with an account
- [Scripts](scripts.md): JSON, long lists, exit codes, and how not to
  post a note twice
- [Reference](reference.md): every command with its options
- [Administration](../admin/README.md): users, keys, settings and the
  audit log
- [Design](../design/09-cli.md): why the tool is as it is

## Running it

**Whoever can run the tool controls the whole installation.** It asks
for no login. It can read and post with every connected account, also
where an administrator in the web interface cannot, and make itself a
superadmin. Give access to the host and to Docker only to people who may
do that.

The tool runs in a container of mikao. Put this function into the
startup file of your shell, such as `~/.bashrc`. All examples here use
it:

```sh
mikao() (
    cd /srv/mikao || exit
    pipe=
    [ -t 0 ] && [ -t 1 ] || pipe=yes
    docker compose exec ${pipe:+-T} -e MIKAO_OPERATOR="$USER" mikao mikao "$@"
)
```

`/srv/mikao` is the directory of the installation from the
[setup guide](../setup.md). For the development stack, write the
directory of your work tree instead. `-T` is for input and output that
is not a terminal; without it, Docker refuses input from a file or a
pipe.

```console
$ mikao user list
NAME   ROLE        STATE    TOTP  CREATED                     ID
alice  superadmin  enabled  off   2026-12-29 02:35:08 +00:00  01a2bfa6-c863-76d7-9ce2-1614db210d2a
bob    user        enabled  off   2026-12-29 02:35:09 +00:00  01a2bfa6-cc73-752e-9458-7f47b5289a8f
```

`mikao --help` lists the commands, and `--help` after a command explains
it. If you have the package `bash-completion`, this lets bash complete
commands and options from the next login on:

```sh
mkdir -p ~/.local/share/bash-completion/completions
mikao completion bash >~/.local/share/bash-completion/completions/mikao
```

- mikao has to be running, as the tool uses its container. If it is not,
  Docker says `service "mikao" is not running`.
- The production stack also has a container called `tool`. It is only
  for the [keys](../setup.md#replacing-the-encryption-key): it reaches
  no servers, and what it changes about an account may show late in the
  web interface.
- Times are printed in the time zone of the container, which is UTC. Add
  `-e TZ=Asia/Tokyo` before `-e MIKAO_OPERATOR` for one of your own.

### In a container of its own

Two things need another container than that of the server: attaching
files, which it cannot see, and following a timeline in a script. In the
production stack, write this to `/srv/mikao/cli.yaml`, with the
directory of your sources:

```yaml
services:
  cli:
    extends:
      file: /home/alice/mikao/deploy/production/compose.yaml
      service: mikao
    profiles: [cli]
    healthcheck: {disable: true}
```

Then add `:/srv/mikao/cli.yaml` to the end of `COMPOSE_FILE` in
`/srv/mikao/.env`. This runs a command in a new container, which is
removed afterwards:

```sh
cd /srv/mikao
docker compose run --rm --no-deps -e MIKAO_OPERATOR="$USER" cli user list
```

- The service `mikao` cannot be used for this in production: with Caddy
  it has a fixed network address, which the server occupies.
- The development stack needs no such file. Write `mikao` in place of
  `cli` there.
- Behind your own reverse proxy, the network has room for four of these
  containers at a time.
- Stop those that are still running before you upgrade mikao: the
  upgrade does not, and they would go on with the old version.

### Your name in the audit log

The audit log names who has run a command. A container does not know who
you are, so the function above says it with `MIKAO_OPERATOR`:

```console
$ mikao audit list --limit 1
TIME                        KIND          ACTOR            ACTION            SUBJECT                DETAILS
2026-12-29 02:42:59 +00:00  command_line  nonroot (alice)  connection.check  alice@misskey.example  owner=alice
There is more; continue with --after 01a2bfad-fb17-7f3e-8f2e-65c277f166e3
```

The first name is the user of the process, and the one in parentheses is
what `MIKAO_OPERATOR` says, or else sudo:

| Run                                                 | Recorded           |
|-----------------------------------------------------|--------------------|
| in the development stack                            | `nonroot`          |
| the same with `-e MIKAO_OPERATOR=alice`             | `nonroot (alice)`  |
| in a production stack that the user 1000 installed  | `uid 1000`         |
| the same with `-e MIKAO_OPERATOR=alice`             | `uid 1000 (alice)` |
| in a production stack that root installed           | `nonroot`          |
| without a container, by alice                       | `alice`            |
| without a container, by alice with sudo             | `root (alice)`     |

Anybody can set `MIKAO_OPERATOR` to anything. It helps to remember who
did what, and proves nothing.

## Passwords, tokens and codes

A secret is never an option or an argument: other users of the host
could see it, and it would stay in the history of your shell. The tool
asks for it and does not show what you type:

```console
$ mikao user create bob
New password for bob:
Repeat it:
Name:     bob
Role:     user
State:    enabled
TOTP:     off
Created:  2026-12-29 02:35:09 +00:00
ID:       01a2bfa6-cc73-752e-9458-7f47b5289a8f
```

In a script, give it on standard input, as the only line. It can come
from a file that only you can read, or from a password manager:

```sh
mikao account set-key alice@misskey.example <token.txt
```

With plain `docker exec`, typing a secret needs `-it`, and a pipe needs
`-i`.

Don't write `echo` and the secret in front of a pipe: that ends up in
the history, too.

For passwords there is also `--generate-password`. It prints a new
password once, after the change was made, and nothing can show it again.

## Connecting accounts

An account belongs to a user of mikao, whom `--owner` names.

### On Misskey and its forks

1. In the web interface of the server, open the settings, then "Service
   integration", and generate an access token.
   `mikao account add --help` lists the permissions it needs. Without
   `read:account`, mikao refuses it. If others are missing, only what
   needs them does not work.
2. Run this and paste the token twice. It is not shown.

```console
$ mikao account add misskey.example --owner alice
New access token for misskey.example:
Repeat it:
Account:    alice@misskey.example
Name:       Alice
Owner:      alice
State:      active
Connected:  2026-12-29 02:35:10 +00:00
Checked:    2026-12-29 02:35:10 +00:00
ID:         01a2bfa6-d1e7-724b-880f-339e1a4e95fa
```

Whoever has the token can use the account, so don't keep a copy. Sharkey
and misskey.io do not let mikao revoke tokens. The command says so
before it asks for one: such a token stays valid until you delete it on
the server.

### On Mastodon

There is no token to copy. The command prints an address. Open it in a
browser, log in as the account you want to connect, and approve mikao.
The server then shows a code; paste it.

```console
$ mikao account add mastodon.example --owner alice
With accounts on Mastodon servers, mikao can read, follow and show notifications,
but not post so far. The server's page asks for write access to posts all the
same: marking notifications as read belongs to that there.
Open this page in a browser, log in as the account and approve mikao:

  https://mastodon.example/oauth/authorize?client_id=...

The server then shows a code, which is good for ten minutes.
The code:
Account:    alice@mastodon.example
Name:
Owner:      alice
State:      active
Connected:  2026-12-29 02:35:13 +00:00
Checked:    2026-12-29 02:35:13 +00:00
ID:         01a2bfa6-daee-7741-8054-da827284c5c2
```

The address is much longer than here. Copy all of it.

### Looking after them

```console
$ mikao account list
OWNER  ACCOUNT                 STATE   CHECKED                     ID
alice  alice@misskey.example   active  2026-12-29 02:35:10 +00:00  01a2bfa6-d1e7-724b-880f-339e1a4e95fa
alice  alice@mastodon.example  active  2026-12-29 02:35:13 +00:00  01a2bfa6-daee-7741-8054-da827284c5c2
alice  team@misskey.example    active  2026-12-29 02:35:13 +00:00  01a2bfa6-dec3-7972-831d-c2b250f7d614
bob    team@misskey.example    active  2026-12-29 02:35:15 +00:00  01a2bfa6-e65c-73c4-87c8-fc6ca55c4aa0
```

`account show` prints one of them as it was last checked, and
`account check` asks its server again. If the server refuses the token,
the state is `invalid`. The command succeeds in that case, too.

If a permission is missing, there is a line `Lacks`:

```console
$ mikao account show alice@mastodon.example
Account:    alice@mastodon.example
Name:
Owner:      alice
State:      active
Lacks:      read:notifications write:notifications write:following
            "mikao account set-key" asks the server for that; the connection stays as it is
Connected:  2026-12-29 02:35:13 +00:00
Checked:    2026-12-29 02:35:13 +00:00
ID:         01a2bfa6-daee-7741-8054-da827284c5c2
```

`account set-key` repairs that, and an `invalid` account as well. For
Misskey, make a new token with all permissions first; for Mastodon,
approve mikao once more. The connection keeps its scheduled posts. The
old token is revoked if the server allows that.

```sh
mikao account set-key alice@mastodon.example
```

- `account disable` keeps an account from being used, also by its owner,
  until `account enable`.
- `account remove` removes the connection, deletes its scheduled posts
  and has the server revoke the token. If that is not possible, the
  connection is removed all the same, and the command says that the
  token may still be valid.

## Several users with the same account

Users can share an account: each connects it. Then `--owner` has to say
whose connection you mean, in every command:

```console
$ mikao account show team@misskey.example
mikao: account "team@misskey.example": several users have connected this account; name one with --owner
```

```console
$ mikao account show team@misskey.example --owner bob
Account:    team@misskey.example
Name:       The team
Owner:      bob
State:      active
Connected:  2026-12-29 02:35:15 +00:00
Checked:    2026-12-29 02:35:15 +00:00
ID:         01a2bfa6-e65c-73c4-87c8-fc6ca55c4aa0
```

The ID of the connection works in place of the address, and needs no
`--owner`. Each connection has scheduled posts of its own.

## What does not work with Mastodon accounts

mikao reads with these accounts, shows notifications and follows. These
end with the exit code 4 and ask the server nothing:

- `note post`, `reply`, `quote`, `renote`, `delete`, `react`, `unreact`
  and `vote`
- all of `mikao schedule`
- `--follow`

```console
$ mikao note post "Hello" --account alice@mastodon.example
mikao: alice@mastodon.example: mikao cannot do this yet with accounts on this server
```

There is no `social` timeline, and the server keeps only the newest
posts of the home timeline. If it says that it is still putting the
timeline together, look again in a minute. Texts are printed without
their markup, with the address of each link.
