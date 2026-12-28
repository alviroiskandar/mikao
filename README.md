# mikao

mikao is a self-hosted web client for Misskey. One mikao user can
connect several Misskey accounts, on one server or many, and use them
side by side, each under its own URL. A command line tool, `mikao`,
does everything the web interface does.

## State

mikao is being built and not usable yet: users can log in, change their
password, end their sessions and connect Misskey accounts, but not read
or post with them. The command line manages users and their Misskey
connections, and reads the audit log. Superadmins can change the system
settings, there or in the browser.

## Documentation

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

`docker compose ps` shows the ports the stack got on 127.0.0.1.
The command line runs inside it:

    docker compose exec mikao mikao bootstrap <name>
                        create the first superadmin
    docker compose exec mikao mikao --help
                        list the commands
