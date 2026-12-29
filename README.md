# mikao

mikao is a self-hosted web client for Misskey, Sharkey and Mastodon. One mikao
user can connect several accounts, on one server or many, and use them
side by side, each under its own URL. A command line tool, `mikao`,
does everything the web interface does.

## State

mikao is being built: users can log in, also with a code from an
authenticator app as a second step, change their password, end their
sessions, connect accounts, read timelines, threads, profiles
and notifications with them, follow users, post, reply, renote, react
and vote, at once or at a later time. New notes and notifications appear
on open pages by themselves. Administrators manage users and their
connections, read the audit log and change the system settings. All of
this is possible on the command line too.

It works with Misskey from release 2026.9.0 on, with Sharkey from
2025.4.7 on, with yojo-art from 1.12.0 on, and with the variant that
misskey.io runs. Other forks may work, but are not tested.

- Sharkey and misskey.io do not let mikao revoke access tokens: one that
  mikao no longer needs stays valid until you delete it in the settings
  of your server.
- yojo-art sends every note to other servers, so mikao does not offer to
  keep one on the server there. Searches find your notes as the settings
  of your account there say. If you have chosen nothing, only you find
  them.

With accounts on Mastodon servers from release 4.7.0 on, mikao reads
timelines, threads and profiles, shows notifications, follows users and
answers follow requests. It does not post, favourite or vote with them yet,
and its pages do not update by themselves. Accounts that were connected when
mikao only read there need another approval for the rest, on the page of your
connections. Other software with Mastodon's API, such as GoToSocial, is refused.

## Documentation

- [docs/setup.md](docs/setup.md): installing mikao, upgrades, backups
  and troubleshooting.
- [docs/design.md](docs/design.md): the design, its decisions and
  their reasons.
- [docs/TODO.md](docs/TODO.md): the open work, one item per file
  under docs/todo/.

## Contributing

Development happens on the `dev` branch. With Docker, make and git:

    make ci     run every check; -j4 is faster
    make up     start the development stack
    make down   stop it

    make misskey-up     start two local Misskey instances
    make test-misskey   run the tests that need them
    make test-misskey-web
                        the same for those in a browser
    make forks-up, make test-forks, make test-forks-web
                        the same with local forks of Misskey

    make mastodon-up    start two local Mastodon instances
    make test-mastodon  run the tests that need them
    make test-mastodon-web
                        the same for those in a browser

    make test-production
                        install the production stack and use it

`docker compose ps` shows the ports the stack got on 127.0.0.1.
The command line runs inside it:

    docker compose exec mikao mikao bootstrap <name>
                        create the first superadmin
    docker compose exec mikao mikao --help
                        list the commands
