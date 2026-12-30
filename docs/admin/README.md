# Administering mikao

What administrators do after [the installation](../setup.md), by task.
[Configuration](configuration.md) lists every variable and system
setting, the [guide to the command line](../cli/README.md) every
command. Upgrades, backups and troubleshooting are in the
[setup guide](../setup.md).

- [Before you begin](#before-you-begin)
- [The first superadmin](#the-first-superadmin)
- [Roles](#roles)
- [Users](#users)
- [Forgotten passwords](#forgotten-passwords)
- [A lost second step](#a-lost-second-step)
- [Who may connect what](#who-may-connect-what)
- [Connections of others](#connections-of-others)
- [The audit log](#the-audit-log)
- [Encryption keys](#encryption-keys)
- [Servers that block yours](#servers-that-block-yours)
- [After a suspected break-in](#after-a-suspected-break-in)

## Before you begin

Administrators can do most of this in the web interface, on the pages
under `/admin`. The command line can do all of it, for every role.

**Whoever can run commands controls everything:** it asks for no login,
reads and posts with every connected account, and has the encryption
key. So has everybody who may use Docker on the host.

The examples are run in the directory of the installation, `/srv/mikao`,
with this abbreviation. Put your own name in place of `alice`:

    cd /srv/mikao
    alias mikao='docker compose exec -e MIKAO_OPERATOR=alice mikao mikao'

The name goes into [the audit log](#the-audit-log). In scripts and pipes
add `-T` behind `exec`.

If mikao does not run, `docker compose exec` cannot help. These two
start a container of their own:

- `docker compose run --rm tool <command>` has the database, and is the
  only one that can change the key file. It reaches neither servers nor
  Redis. So don't delete users or remove connections with it: their
  access tokens would not be revoked.
- `docker compose run --rm mikao <command>` can do everything else. Use
  it only while mikao is stopped.

Never put a password or an access token into a command: others can see
it in the list of processes, and it stays in the history of the shell.
Commands ask for them, or read them from standard input.

## The first superadmin

    $ mikao bootstrap alice --generate-password
    Name:      alice
    Role:      superadmin
    State:     enabled
    TOTP:      off
    Created:   2026-12-29 02:28:16 +00:00
    ID:        01a2bfa0-7fb4-7787-9827-5c6dc30433cf
    Password:  XEQFGKSK53UIJBWLCWUOPPFBKN

The password is shown this once. Without `--generate-password` the
command asks for one, of at least 15 characters. It works only as long
as there is no superadmin. Then log in, and on `/settings/account`
choose a password of your own and turn on the second login step.

Have two superadmins, so that one can help the other:

    mikao user create carol --role superadmin

## Roles

| Action                                  | `user` | `admin`        | `superadmin` |
|-----------------------------------------|--------|----------------|--------------|
| Use one's own accounts                  | yes    | yes            | yes          |
| See, create, rename, disable, enable and delete users; reset their password; turn off their second step | no | of role `user` | yes |
| Change the role of a user               | no     | no             | yes          |
| See, disable, enable and remove connections of others | no | of role `user` | yes |
| Read and change system settings         | no     | no             | yes          |
| Read the audit log                      | no     | no             | yes          |

- An `admin` does not see that other administrators exist, except that
  their names are taken.
- Only superadmins can rename, disable or delete themselves. Nobody can
  reset their own password or turn off their own second step as an
  administrator; both are on `/settings/account`, with the password.
- The last enabled superadmin cannot be disabled, deleted or given
  another role, not even on the command line.
- The command line may do what a superadmin may, and also use the
  accounts of others, which nobody can in the web interface.

To change a role, which ends the sessions of the user:

    mikao user set-role carol admin

On the web: `/admin/users/<id>`.
[Why it is so](../design/03-identity.md#roles).

## Users

On the web: `/admin/users`, `/admin/users/new` and `/admin/users/<id>`.

    $ mikao user create bob --generate-password
    Name:      bob
    Role:      user
    State:     enabled
    TOTP:      off
    Created:   2026-12-29 02:28:16 +00:00
    ID:        01a2bfa0-80fc-7323-9b9b-5e98269011ad
    Password:  WXRTOCZVULWHLHF5GMKLHJTYWJ

The password is shown this once; on the web, mikao always makes it up.
Give it to the user in a way that nobody else can read, and have them
change it. A name has 1 to 32 letters (a-z), digits, dots, hyphens and
underscores. Upper and lower case count as the same name.

    $ mikao user list
    NAME   ROLE        STATE    TOTP  CREATED                     ID
    alice  superadmin  enabled  off   2026-12-29 02:28:16 +00:00  01a2bfa0-7fb4-7787-9827-5c6dc30433cf
    bob    user        enabled  off   2026-12-29 02:28:16 +00:00  01a2bfa0-80fc-7323-9b9b-5e98269011ad
    carol  admin       enabled  off   2026-12-29 02:28:17 +00:00  01a2bfa0-82de-7ee5-b178-6c51bf640122
    dave   user        enabled  off   2026-12-29 02:28:17 +00:00  01a2bfa0-845c-73da-85a3-82144088ebf7

`TOTP` says whether the user has a second login step. Renaming changes
only the name, which the user then logs in with:

    mikao user rename bob robert

### Disabling and deleting

    mikao user disable bob
    mikao user enable bob
    mikao user delete bob

| What becomes of     | when disabled                       | when deleted                |
|---------------------|-------------------------------------|-----------------------------|
| the sessions        | end at once, also after enabling    | end at once                 |
| the connections     | stay, but are not used              | are deleted                 |
| the access tokens   | stay valid on the servers           | are revoked if the server allows it |
| scheduled posts     | wait; see below                     | are deleted and never sent  |
| the entries in the audit log | stay                       | stay                        |
| the name            | stays taken                         | is free for somebody else   |

- Whoever tries to log in as a disabled user is told the same as with a
  wrong password.
- A scheduled post that comes due while its author is disabled is sent
  if you enable them **within an hour** of its time. After that it has
  failed, and the author has to decide about it. A post that is being
  sent at the very moment still goes out.
- **Deleting cannot be undone.** Only a [backup](../setup.md#restoring)
  brings a user back, with everybody else as they were then. Disable
  first if you are not sure.
- The command says which access tokens could not be revoked, because the
  server does not allow that or cannot be reached:

      $ mikao user delete erin
      Access tokens that a server does not let mikao revoke stay valid until they are deleted there. Delete erin (role user, id 01a2bfa5-7cbb-7a59-9776-4d9abff13710) for good? [y/N] y
      The old access token of erin@misskey.example may still be valid (i/revoke-token: outcome unknown, status 503). Its user can revoke it in Misskey's settings.
      deleted erin

  Tell the user. mikao has forgotten the token and cannot try again.

## Forgotten passwords

    mikao user reset-password bob --generate-password

On the web: `/admin/users/<id>`. It shows the new password once and ends
all sessions of the user. The second login step stays on. Without
`--generate-password`, the command asks for a password.

Make sure that it is really they who ask. If all superadmins have
forgotten theirs, use the command line; it needs no login.

Whoever is told to wait after too many failed attempts has to: a new
password does not shorten that. It takes 15 minutes at most, or a day
for codes of the second step. A browser in which they have logged in
before is counted apart.

## A lost second step

Users who have lost their authenticator app log in with a recovery code,
turn the step off on `/settings/account` with another one, and set it up
again. Without recovery codes, somebody who may reset their password can
turn it off, on `/admin/users/<id>` or with

    mikao user disable-totp bob

This ends their sessions, and deletes the secret and the recovery codes.
**From then on the password alone is enough**, so have the user log in
and set the step up again at once. If somebody else may know the
password, reset it first.

The **last superadmin**, whom nobody else can help, uses the same
command for themselves. If they have forgotten the password as well:

    mikao user reset-password alice --generate-password
    mikao user disable-totp alice

If a user still has the app and the recovery codes work but the codes of
the app do not, see
[Troubleshooting](../setup.md#troubleshooting).

## Who may connect what

By default, users can connect accounts on any public server, up to a
number for each user. Three
[system settings](configuration.md#system-settings) limit that, for
superadmins and the command line too. On the web: `/admin/settings`.

    mikao settings list
    mikao settings set allowed-servers misskey.example.com misskey.example.net
    mikao settings set connections-per-user 5
    mikao settings set new-connections false

They are for new connections only. **Taking a server off the list does
not end what goes on there**: disable or remove the connections to it.

## Connections of others

On the web: `/admin/connections`, or `/admin/connections?owner=<id>` for
those of one user.

    $ mikao account list
    OWNER  ACCOUNT               STATE   CHECKED                     ID
    bob    bob@misskey.example   active  2026-12-29 02:28:18 +00:00  01a2bfa0-8649-76a3-b7c9-c273da8d7417
    dave   dave@misskey.example  active  2026-12-29 02:28:18 +00:00  01a2bfa0-87fd-7f01-a0cb-d288df74b726

`--owner <user>` lists those of one user. Other commands need it if
several users have connected the same account.

| To                          | Run                                         |
|-----------------------------|---------------------------------------------|
| keep it from being used     | `mikao account disable bob@misskey.example` |
| allow it again              | `mikao account enable bob@misskey.example`  |
| end it for good             | `mikao account remove bob@misskey.example`  |

- **Disabling** ends its use at once. The owner is told that an
  administrator did it, and can neither enable, remove, nor renew the
  connection, nor connect the account again. Its access token stays
  valid on the server. Scheduled posts wait as with
  [disabled users](#disabling-and-deleting).
- **Enabling** on the web undoes only what an administrator did, not
  what the owner did. The command undoes both.
- **Removing** revokes the access token if the server allows it, and
  deletes the scheduled posts. The owner can connect the account again,
  unless the [settings](#who-may-connect-what) forbid it.
- You manage your own connections on `/settings/connections`. If an
  administrator has disabled one of a superadmin, another superadmin or
  the command line has to enable it.

**What administrators see** in the web interface is the owner, the
account, the state, and when it was connected and checked. They see no
notes, notifications or scheduled posts, and cannot post. Nobody is ever
shown an access token, not even its owner. The **command line can read
and post** with every account that is active, and each use is recorded.

## The audit log

On the web: `/admin/audit`, for superadmins.

    $ mikao audit list --limit 4
    TIME                        KIND          ACTOR             ACTION                       SUBJECT              DETAILS
    2026-12-29 02:33:41 +00:00  command_line  uid 1000 (alice)  connection.create            zoe@misskey.example  by=key owner=dave
    2026-12-29 02:33:13 +00:00  command_line  uid 1000 (alice)  user.enable                  bob
    2026-12-29 02:33:13 +00:00  command_line  uid 1000 (alice)  connection.cancel_scheduled  bob@misskey.example  owner=bob
    2026-12-29 02:33:13 +00:00  command_line  uid 1000 (alice)  connection.read_scheduled    bob@misskey.example  owner=bob
    There is more; continue with --after 01a2bfa5-0812-7e79-bcff-3ba7f120abcf

`--json` prints it for programs, with the ids of users and connections.

What is recorded:

| Action                              | When                                   |
|-------------------------------------|----------------------------------------|
| `user.login`                        | a login, with the address and which second step |
| `user.create`, `user.rename`, `user.disable`, `user.enable`, `user.delete`, `user.change_role`, `user.reset_password` | somebody administers a user |
| `user.disable_totp`                 | the second step is turned off, by the user or for them |
| `user.change_password`, `user.enable_totp`, `user.renew_recovery_codes` | users change their own login |
| `connection.create`, `connection.replace_key`, `connection.disable`, `connection.enable`, `connection.remove` | connections change, by their owner or somebody else |
| `setting.change`                    | with the old and the new value         |
| `encryption_key.rotate`, `encryption_key.abandon` | everything is encrypted anew, or a key is given up |

These are recorded **only for the command line**, since it can use the
accounts of others:

- `user.save_account_set`, `user.delete_account_set`
- `connection.check`, `connection.read_timeline`,
  `connection.read_note`, `connection.read_profile`,
  `connection.read_notifications`, `connection.read_follow_requests`,
  `connection.read_emojis`, `connection.read_scheduled`
- `connection.post`, `connection.renote`, `connection.delete_note`,
  `connection.react`, `connection.unreact`, `connection.vote`,
  `connection.upload`
- `connection.follow`, `connection.unfollow`,
  `connection.cancel_follow_request`,
  `connection.accept_follow_request`,
  `connection.reject_follow_request`,
  `connection.mark_notifications_read`
- `connection.schedule`, `connection.edit_scheduled`,
  `connection.cancel_scheduled`, `connection.retry_scheduled`,
  `connection.resolve_scheduled`

**Not recorded** are failed logins, logouts, what users do with their
own accounts in the web interface, `mikao key create` and `key add`, and
backups and restores. No entry has a password, an access token or the
text of a note.

Entries are kept for good: mikao has nothing that changes or deletes
them, and they stay when users are deleted. They have network addresses,
which may matter for your privacy policy. A restore brings back the log
of the backup.

What the names prove:

- `user`: the name of a mikao user who was logged in, as it was then.
- `command_line`: the first part is the user of the operating system
  that the command ran as. In an installation that is `MIKAO_USER` for
  everybody: its number, or `nonroot` if root has installed mikao. The
  name in parentheses is what the caller
  claims with `MIKAO_OPERATOR`, or what sudo says. It helps honest
  people to remember, and **proves nothing**.
- Whoever has the command line or the database can also write or delete
  entries. To have evidence against them, copy the log to another host
  regularly.

## Encryption keys

`/srv/mikao/secrets/key/mikao.key` has the keys that encrypt what is
secret in the database: the access tokens of all connections, the
secrets of authenticator apps, and those of mikao's applications at
Mastodon servers. Each line is a key, with its id first. The top one
encrypts what is new, and the others only read what is older. Passwords
and recovery codes do not need it.

Whoever has this file **and** the database, or a backup of it, has every
connected account. So keep a copy, but
[not with the backups](../setup.md#backups). It must belong to
`MIKAO_USER` and have the mode 600. The web interface has no page for
it.

    $ mikao key list
    ID                STATE    CONNECTIONS  TOTP USERS  APPLICATIONS
    7fc12106303ebeee  current  2            0           0
    6cba380fb077c22e  unused   0            0           0

| State      | Meaning                                                  |
|------------|----------------------------------------------------------|
| `current`  | encrypts what is new                                     |
| `in use`   | something still needs it                                 |
| `unused`   | nothing in the database needs it, but older backups may  |
| `missing`  | something needs it and the file lacks it: **find it**    |
| `given up` | the file lacks it, and what needed it was given up       |

### Replacing the key

Do this if somebody may have seen the key file. mikao keeps running.

    $ docker compose run --rm tool key add
    Now run "mikao key rotate", so that the older keys are no longer needed.
    added the key 7fc12106303ebeee to /keys/mikao.key

    $ docker compose run --rm tool key rotate
    ID                STATE    CONNECTIONS  TOTP USERS  APPLICATIONS
    7fc12106303ebeee  current  1            1           0
    6cba380fb077c22e  unused   0            0           0
    The key 6cba380fb077c22e is no longer used. Keep it as long as you may restore a backup of the database from before.

1. If the key file lacks a key, `key rotate` ends with an error that
   names it. What needs that key was left out, and the rest is encrypted
   with the new one. See [A lost key](#a-lost-key).
2. **Copy the key file to your safe place again.** The old copy cannot
   read what is encrypted now.
3. Once you need no backup from before, delete the line of the `unused`
   key from the file and from the copy, **by its id**. If you delete the
   wrong line, nobody may notice at first, as the running mikao can
   still remember the key. Later its connections fail, and mikao does
   not start again. So look at `mikao key list` afterward: nothing may
   be `missing`.

If somebody may have seen the database as well, a new key does not help:
see [After a suspected break-in](#after-a-suspected-break-in).

### A lost key

mikao does not start if the file or a needed key is missing. If it still
runs, it remembers the keys and goes on, until it is restarted or
another key file is there. So look for the copy first. **Neither restart
mikao nor make a new file** before that. Put the copy in place, with the
right owner and mode, and start mikao:

    install -m 600 <copy of the key file> /srv/mikao/secrets/key/mikao.key
    docker compose up --detach --wait

If there is a file but it lacks a key, or a new one was made already,
don't replace it: add the lines from the copy at its end.

Only if the key is **lost for good**, give it up. If the file is gone,
make a new one first. Then give up every key that is `missing`; the
command asks before it does so:

    $ docker compose run --rm tool key create
    created /keys/mikao.key with the key e8bc86c5ec2cc8a0

    $ docker compose run --rm tool key list
    ID                STATE    CONNECTIONS  TOTP USERS  APPLICATIONS
    e8bc86c5ec2cc8a0  current  0            0           0
    9cb68b937f958f4b  missing  5            1           0

    $ docker compose run --rm tool key abandon 9cb68b937f958f4b
    5 connections need a new access token
    1 users need a recovery code to log in, or "mikao user disable-totp"

    $ docker compose up --detach --wait

This is what is lost:

- **Connections** become `invalid`. Their owners approve mikao again, or
  enter a new access token, on `/settings/connections`. The connection
  and its scheduled posts stay. A post that comes due meanwhile waits
  for an hour and then fails. mikao cannot revoke the old tokens: the
  owners should delete them in the settings of their servers.
- **Authenticator apps** do not work any more, but these users still
  need a second step. They log in with a recovery code, turn the step
  off with another one, and set it up again. For those without one,
  [turn the step off](#a-lost-second-step).
- **Applications at Mastodon servers** are forgotten. mikao registers
  new ones.

If the key turns up later, add its line at the end of the key file.
Connections that have no new token yet work again after
`mikao account check <account>`. The secrets of the apps were deleted
and do not come back.

For a fresh host with a backup but without the key, see
[Restoring](../setup.md#restoring).

## Servers that block yours

Some servers, or the services that protect them, refuse the addresses of
hosting companies. mikao then says that the server refuses its
connections. Ask its administrators first. If you have a proxy
elsewhere, mikao can use it for these servers, whatever they run. It can
be a SOCKS5, HTTP or HTTPS proxy.

1. Write its URL, `socks5://user:password@host:port`, or with `http` or
   `https` in place of `socks5`, into `/srv/mikao/secrets/proxy` with an
   editor. Then make it readable for
   mikao alone, with the numbers of `MIKAO_USER` from `.env`:

       chmod 600 /srv/mikao/secrets/proxy
       sudo chown <MIKAO_USER> /srv/mikao/secrets/proxy

2. Write a Compose file of your own, such as `/srv/mikao/proxy.yaml`,
   with the servers to use it for:

       services:
         mikao:
           environment:
             MIKAO_MISSKEY_PROXY_FILE: /run/secrets/proxy
             MIKAO_MISSKEY_PROXY_HOSTS: misskey.example.com,misskey.example.net
           volumes:
             - ${MIKAO_DIR}/secrets/proxy:/run/secrets/proxy:ro

   If you use the service [`cli`](../cli/README.md#in-a-container-of-its-own),
   give it the same.

3. Add `:/srv/mikao/proxy.yaml` to the line `COMPOSE_FILE` in `.env`,
   and run `docker compose up --detach --wait`.

Whoever runs the proxy sees which of these servers are used, but not
what is said. If it fails, they cannot be reached. The browsers of your
users load pictures without it. See
[the variables](configuration.md#mikao_misskey_proxy) for the details.

## After a suspected break-in

**Somebody else was in a user's account.**

1. `mikao user disable bob` ends all sessions and keeps them out.
2. Look at the audit log: logins with their addresses, and changes such
   as `user.enable_totp`, `connection.create` or `user.change_password`.
   What was read or posted is not in there; the user has to look at
   their accounts on the servers.
3. Look for posts that the intruder has scheduled, for each connection,
   and cancel them. Once the user is enabled again, they are sent.

       mikao schedule list --account bob@misskey.example --owner bob
       mikao schedule cancel <id> --account bob@misskey.example --owner bob

4. `mikao user reset-password bob --generate-password`. If the intruder
   may have turned on the second step, or have seen its secret or the
   recovery codes, also `mikao user disable-totp bob`.
5. `mikao user enable bob`, and give them the new password.

mikao never shows access tokens, so whoever was only logged in has none
from it.

**It was an administrator.** Do the same for them. The last superadmin
cannot be disabled: begin with `mikao user reset-password`, which ends
the sessions as well, and leave out `disable` and `enable`. Then look
for what they have changed, in `mikao user list`, `mikao settings list`
and the audit log: users, roles, settings. Whoever got a password from
the intruder needs a new one, so look for `user.create`,
`user.reset_password` and `user.disable_totp`. The log cannot be changed
in the web interface.

**Somebody had access to the host, to Docker, or to the database and the
key file.** They have all access tokens, also older ones that a server
did not let mikao revoke, and the secrets of all authenticator apps.
They can have changed the audit log. A new encryption key does not help
against that.

1. `docker compose stop mikao`. Nothing is read or sent any more. Until
   the last step, mikao stays down, so the commands here differ from
   those above.
2. Tell your users to delete the access tokens of mikao in the settings
   of their servers. That works on every server. Or remove the
   connections, which revokes the tokens where the server allows it, but
   deletes the scheduled posts:

       docker compose run --rm mikao account list
       docker compose run --rm mikao account remove bob@misskey.example --owner bob

3. If you cannot be sure of the host, set up a fresh one and
   [restore](../setup.md#restoring) there, which starts mikao: stop it
   again. The backup may have what the intruder has added.
4. Look for users and roles that should not be there. Then give every
   user a new password, as the old hashes can be guessed at, and turn
   off the second step of those who have one:

       docker compose run --rm tool user list
       docker compose run --rm tool user reset-password bob --generate-password
       docker compose run --rm tool user disable-totp bob

5. [Replace the encryption key](#replacing-the-key).
6. [Replace the database password](../setup.md#replacing-the-database-password).
   The last command there starts mikao.
7. Users log in, set up their second step again, and give their
   connections new access tokens or connect the accounts again.

**Only a backup of the database was seen.** The access tokens and the
secrets of apps in it are encrypted. The hashes of the passwords are
not: have users with a weak password change it. Names, scheduled posts
and the audit log with its addresses are readable.

**Only the key file was seen.** [Replace the key](#replacing-the-key).
