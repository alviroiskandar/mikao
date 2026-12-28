# 9. Command line

`mikao` does everything the web interface does, for whoever runs the
server. It needs the database credentials and the encryption key, so
access to it is full control of the installation; the operating system
decides who has it. It asks for no login.

    mikao bootstrap <name>          create the first superadmin
    mikao migrate                   update the database schema
    mikao serve                     run the web server
    mikao user ...                  manage users
    mikao account ...               manage Misskey connections
    mikao settings ...              read and change system settings
    mikao audit ...                 read the audit log
    mikao timeline, note, react, follow, profile, notifications,
          schedule ...              use a Misskey account

- Commands that use a Misskey account name it with
  `--account <user>@<host>`, and with `--owner <name>` if several mikao
  users have connected it. There is no default account.
- Unlike administrators in the web interface, the command line can read
  and post through any connection. The audit log records each use with
  the operating system user.
- `--json` prints the data the JSON API would return. `--follow` on
  `timeline` and `notifications` shows new entries as they arrive.
- Secrets are read from the terminal or standard input, never from
  arguments, which other users of the host can see.
