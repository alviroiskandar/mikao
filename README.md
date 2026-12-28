# mikao

mikao is a self-hosted web client for Misskey. One mikao user can
connect several Misskey accounts, on one server or many, and use them
side by side, each under its own URL. A command line tool, `mikao`,
does everything the web interface does.

## State

mikao is being built and not usable yet: users can log in, change their
password and end their sessions, but not connect Misskey accounts. The
command line does that. Administrators manage users, read the audit log
and change the system settings, in the web interface or on the command
line.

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

`docker compose ps` shows the ports the stack got on 127.0.0.1.
The command line runs inside it:

    docker compose exec mikao mikao bootstrap <name>
                        create the first superadmin
    docker compose exec mikao mikao --help
                        list the commands
