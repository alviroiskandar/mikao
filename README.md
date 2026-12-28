# mikao

mikao is a self-hosted web client for Misskey. One mikao user can
connect several Misskey accounts, on one server or many, and use them
side by side, each under its own URL. A command line tool, `mikao`,
does everything the web interface does.

## State

mikao is being built: users can log in, also with a code from an
authenticator app as a second step, change their password, end their
sessions, connect Misskey accounts, read timelines, threads, profiles
and notifications with them, follow users, post, reply, renote, react
and vote, at once or at a later time. New notes and notifications appear
on open pages by themselves. Administrators manage users and their
connections, read the audit log and change the system settings. All of
this is possible on the command line too.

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

    make mastodon-up    start two local Mastodon instances
    make test-mastodon  run the tests that need them

    make test-production
                        install the production stack and use it

`docker compose ps` shows the ports the stack got on 127.0.0.1.
The command line runs inside it:

    docker compose exec mikao mikao bootstrap <name>
                        create the first superadmin
    docker compose exec mikao mikao --help
                        list the commands
