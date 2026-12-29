# mikao

mikao is a self-hosted web client for Misskey, Sharkey and Mastodon. One
mikao user can connect several accounts, on one server or many, and use
them side by side, each under its own URL. A command line tool, `mikao`,
does everything the web interface does.

## What it does

- **Read** timelines, threads, profiles and notifications. New notes
  and notifications appear on open pages by themselves, and formulas in
  LaTeX show as formulas.
- **Write:** post, reply, renote, react and vote, at once or at a
  later time.
- **Post with several accounts** at once: choose which, save the choice,
  and see what became of each.
- **See several accounts at once,** in columns that you arrange, once you
  turn advanced mode on in the menu.
- **Follow** users, and answer those who ask to follow you.
- **Log in safely:** with a code from an authenticator app as a second
  step, if you like. You can see and end your sessions.
- **Administer:** manage users and their connections, read the audit log
  and change the system settings.

Accounts on Mastodon servers cannot do quite all of this; see below.

## Supported servers

| Server     | From release | Limits                                 |
|------------|--------------|----------------------------------------|
| Misskey    | 2026.9.0     |                                        |
| Sharkey    | 2025.4.7     | Access tokens stay valid               |
| misskey.io | its variant  | Access tokens stay valid               |
| yojo-art   | 1.12.0       | No notes that stay on the server       |
| Mastodon   | 4.7.0        | No social timeline, no posts that stay |

Other forks of Misskey may work, but are not tested. Other software with
Mastodon's API, such as GoToSocial, is refused.

### Sharkey and misskey.io

They do not let mikao revoke access tokens. One that mikao no longer
needs stays valid until you delete it in the settings of your server.

### yojo-art

It sends every note to other servers, so mikao does not offer to keep
one on the server there. Searches find your notes as the settings of
your account there say. If you have chosen nothing, only you find them.

### Mastodon

What Mastodon does not have is missing: reactions other than favourites,
posts that stay on the server, and the social timeline. The numbers of
favourites, boosts and votes on open pages are up to a few minutes old.
The server deletes a file after a day if no post has it, so a post with
files can be scheduled at most 23 hours ahead.

Accounts that were connected when mikao could not post there need
another approval, on the page of your connections.

## Documentation

- [Setup](docs/setup.md): installing mikao, upgrades, backups and
  troubleshooting.
- [Administration](docs/admin/README.md): users, roles, connections and
  encryption keys, and [every setting](docs/admin/configuration.md).
- [Command line](docs/cli/README.md): using the tool `mikao` in a
  terminal and in scripts, with a reference of all commands.
- [JSON API](docs/api/README.md): what mikao's own pages use. It is
  private; scripts use the command line.
- [Design](docs/design.md): how mikao works, its decisions and their
  reasons.
- [TODO](docs/TODO.md): the open work, one item per file under
  `docs/todo/`.

## Contributing

You need Docker, make and git. Everything else, such as Go and Node,
runs in containers. Development happens on the `dev` branch.

### Run it

Start the development stack, and create the first user, a superadmin:

```sh
make up
docker compose exec mikao mikao bootstrap <name>
```

The stack listens on 127.0.0.1 only. Show the ports it got:

```sh
docker compose ps
```

List the commands of the command line tool:

```sh
docker compose exec mikao mikao --help
```

Stop the stack:

```sh
make down
```

### Check your changes

Run every check before you send a change. `-j4` runs four at a time:

```sh
make -j4 ci
```

### Test with real servers

`make ci` uses imitations of the servers. These tests use real ones,
which run locally. Start the servers you need, then run their tests:

| Servers          | Start              | Test                 | Test in a browser        | Stop                 |
|------------------|--------------------|----------------------|--------------------------|----------------------|
| Misskey          | `make misskey-up`  | `make test-misskey`  | `make test-misskey-web`  | `make misskey-down`  |
| Forks of Misskey | `make forks-up`    | `make test-forks`    | `make test-forks-web`    | `make forks-down`    |
| Mastodon         | `make mastodon-up` | `make test-mastodon` | `make test-mastodon-web` | `make mastodon-down` |

`make test-production` needs none of them. It installs the production
stack as the setup guide says, and uses it.

[Development](docs/design/10-development.md) has the details, such as
the addresses and logins of these servers.

## Credits

The pictures of emoji are those of [Twemoji](https://github.com/jdecked/twemoji),
copyright Twitter, Inc and other contributors, licensed under
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). mikao delivers them
as a font, made by `@sableclient/twemoji-font`.
