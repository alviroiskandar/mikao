# Setting up mikao

From a fresh host to the first connected account, and what comes after:
upgrades, backups, a new encryption key, and what to do when something
fails. The examples install mikao for `https://mikao.example`, with its
sources in `~/mikao`, its data in `/srv/mikao` and its backups in
`/srv/mikao-backups`.

## What you need

- A Linux host with git, Docker Engine 27 or newer and the Compose
  plugin. Whoever may use Docker is as good as root on the host.
- A host name whose A record, and AAAA record if the host has IPv6, point
  to the host. An AAAA record that leads nowhere keeps you from getting a
  certificate.
- Ports 80 and 443, reachable from the internet. If a reverse proxy
  occupies them already, see [below](#behind-your-own-reverse-proxy).
- A way out to the internet over HTTPS, for the servers of the accounts.

Use the same user for all commands here. It may be root; the containers
do not run as root in either case.

## Installing

1. Get the sources. The branch `master` holds releases.

       git clone --branch master <address of the repository> ~/mikao

2. Make the installation. This writes the settings and secrets and builds
   mikao, which takes a few minutes.

       sudo install -d -o "$USER" /srv/mikao /srv/mikao-backups
       ~/mikao/deploy/production/init.sh /srv/mikao mikao.example

3. Copy `/srv/mikao/secrets/key/mikao.key` to a safe place **now**, such
   as a password manager, and never to where the backups of the database
   go. Without this file, no backup brings the connected accounts back.

4. Start it. The command returns when everything runs.

       cd /srv/mikao
       docker compose up --detach --wait

5. Make the first superadmin. This asks for a password of at least 15
   characters; `--generate-password` makes one up instead.

       docker compose exec mikao mikao bootstrap alice

6. Open `https://mikao.example` and log in. On the first start, the
   certificate may take a minute.

7. Connect an account on a Misskey or Mastodon server: open the settings, then the connections,
   enter the address of its server and approve mikao there.

A mikao password opens every connected account. In the settings of their
account, users can turn on a second login step, a code from an
authenticator app. Superadmins should. The clock of the host has to be
right for that, to within half a minute.

Everybody can now connect accounts on any Misskey or Mastodon server. To restrict
that, see the system settings, or `mikao settings list`.

### What is where

| Path in `/srv/mikao`        | What it is                              |
|-----------------------------|-----------------------------------------|
| `.env`                      | the settings, with comments             |
| `secrets/database-password` | the password mikao uses for PostgreSQL  |
| `secrets/key/mikao.key`     | the key that encrypts access tokens and the secrets of authenticator apps |

To keep the database in a directory instead of a volume, create it empty,
give it to the user 999, and set `MIKAO_POSTGRES_DATA` in `.env` to its
absolute path before the first start.

The database is in the Docker volume `mikao_postgres`, and Caddy's
certificates are in `mikao_caddy`. **`docker compose down --volumes`
deletes both.** `docker compose down` alone deletes no data.

`docker compose` finds everything else through `.env`, so run it in
`/srv/mikao`. The files it names there are in `~/mikao/deploy/production`;
keep the sources where they are.

After a change of `.env`, run `docker compose up --detach --wait` again.
To change more than `.env` offers, write a Compose file of your own and
add its path to `COMPOSE_FILE` there. Changed sources would be in the way
of upgrades.

### The command line

`docker compose exec mikao mikao` runs commands in the running server's
container, and `docker compose exec mikao mikao --help` lists them. The
audit log cannot know who you are, unless you say so:

    docker compose exec -e MIKAO_OPERATOR=alice mikao mikao user list

The commands `mikao key create` and `mikao key add` change the key file,
which the server cannot. They run in a container of their own, as shown
[below](#replacing-the-encryption-key).

## Behind your own reverse proxy

If the host has a reverse proxy already, make the installation with

    ~/mikao/deploy/production/init.sh --own-proxy /srv/mikao mikao.example

mikao then listens on `127.0.0.1:8080` and Caddy is left out. `MIKAO_PORT`
in `.env` sets another port. Your proxy must:

- have a certificate for the host name, and redirect HTTP to HTTPS;
- append the client's address to `X-Forwarded-For`, or replace the header
  with it. Otherwise all users count as one client, and a stranger's
  failed logins keep everybody out;
- let WebSockets through, or new notes appear only when a page is loaded;
- allow bodies of 1 GiB, or no larger files can be attached to notes than
  it allows;
- wait some minutes for an answer, as a server can take long to
  store a large file;
- leave the bodies of errors alone, above all with the status 503. mikao
  says in them what went wrong with a server;
- keep the query of `/settings/connections/miauth` out of all its logs,
  and the `Referer` header as well. While an account is being connected,
  that query is as good as an access token.

It should also:

- compress answers, since mikao does not;
- pass on bodies without storing them first, since the progress of an
  upload is otherwise that of the way to the proxy;
- send `Strict-Transport-Security`.

[nginx.conf.example](../deploy/production/nginx.conf.example) does all of
that.

mikao believes `X-Forwarded-For` only from the addresses in
`MIKAO_TRUSTED_PROXIES`. The default is the address under which Docker
passes on connections from the host itself. Set it in `.env` if:

- another proxy or a content delivery network is in front of yours: list
  its networks too, separated by commas, and the default,
  `<MIKAO_NET>.1`;
- your proxy is a container. Then it cannot reach `127.0.0.1` of the
  host. Connect it and mikao to a network of their own in a Compose file
  that you add to `COMPOSE_FILE`, give the proxy a fixed address there,
  and set `MIKAO_TRUSTED_PROXIES` to it.

To see whether it is right, log in and look at the address of your
session in the settings of your account.

## Servers that block yours

Some servers, or the services that protect them, refuse the
addresses of hosting companies. mikao then says that the server refuses
its connections. Ask its administrators first. If you have a SOCKS5 proxy
elsewhere, mikao can use it for these servers, whatever they run. Write its URL,
`socks5://user:password@host:port`, into `/srv/mikao/secrets/proxy` with
the mode 600, and add a Compose file of your own to `COMPOSE_FILE`:

    services:
      mikao:
        environment:
          MIKAO_MISSKEY_PROXY_FILE: /run/secrets/proxy
          MIKAO_MISSKEY_PROXY_HOSTS: misskey.example
        volumes:
          - /srv/mikao/secrets/proxy:/run/secrets/proxy:ro

## Upgrading

    cd ~/mikao
    git pull
    deploy/production/upgrade.sh /srv/mikao /srv/mikao-backups

This builds the new version, stops mikao, makes a backup, updates the
database and starts everything again. mikao is down from the backup until
the end, usually for less than a minute. Building needs no downtime.

If a step fails, the script says so and mikao may stay down. Each change
of the database is made completely or not at all, but of several changes
some may have been made. An older mikao refuses to run with a newer
database. So the way back is the backup, with the version from before:

    cd ~/mikao
    git checkout <version from before>
    deploy/production/restore.sh /srv/mikao <backup that the script named>

What was done in mikao after the backup is lost then.

If mikao can do more with accounts on Mastodon servers after an upgrade, the
servers may have to ask their users for that. These accounts go on working as
before, and the page of connections says what is missing until its user has
approved mikao there again.

Upgrades of mikao bring newer images of PostgreSQL, Redis and Caddy. A new
*major* version of PostgreSQL cannot read the files of the one before.
Such an upgrade says so in its release, and needs these steps instead:

1. Make a backup **before** `git pull`, and try it with `drill.sh`.
2. `docker compose down` in `/srv/mikao`, then
   `docker volume rm mikao_postgres`.
3. `git pull`, then restore the backup with `restore.sh`.

## Backups

    ~/mikao/deploy/production/backup.sh /srv/mikao /srv/mikao-backups

writes the database into a new file and prints its name. mikao keeps
running. For a backup every night, put this into the crontab of the same
user:

    15 3 * * * $HOME/mikao/deploy/production/backup.sh /srv/mikao /srv/mikao-backups >/dev/null

It prints nothing unless it fails, and cron mails what is printed. Old
files are not deleted.

- **Copy the backups to another host.** They don't help against a broken
  disk otherwise.
- **Never keep them with the key file.** The access tokens in a backup are
  encrypted, so whoever has only the backup cannot use the connected
  accounts, nor make codes for the second login step of users. With the key
  file, they can. Leave `/srv/mikao/secrets` out
  of backups of the whole host, or send those elsewhere.
- They are not encrypted beyond that. They have the names of users and
  accounts, the audit log with network addresses, and hashes of the
  passwords and recovery codes. To store them with somebody you don't trust, encrypt them
  first, for example with `age` or `gpg`.
- Redis needs no backup. Of `/srv/mikao`, only the key file does.

Try from time to time whether a backup is good:

    ~/mikao/deploy/production/drill.sh /srv/mikao <backup>

This loads it into a database of its own, decrypts every access token and
every secret of an authenticator app with the installation's key file, and removes everything again. It neither
touches the running mikao nor connects to anything. To try the copy of
the key file as well, give it an installation made with that copy, as in
the next section.

## Restoring

On the host that made the backup:

    ~/mikao/deploy/production/restore.sh /srv/mikao <backup>

It asks first. mikao runs until the backup has been loaded into a new
database and brought up to date; only then does that replace the old one.
If something fails before, the database is as it was and mikao goes on
running. Do not restore while a backup is being made.

The database that was replaced is kept, under the name `mikao_replaced`,
until the next restore. If you chose the wrong backup, write it into a
file and restore that:

    cd /srv/mikao
    docker compose exec -T --user postgres postgres \
        pg_dump --username=postgres --format=custom mikao_replaced >before.dump
    ~/mikao/deploy/production/restore.sh /srv/mikao before.dump

If all is well, delete it, as it takes space and has all the old data:

    docker compose exec -T --user postgres postgres \
        dropdb --username=postgres mikao_replaced

On a fresh host, put the key file in place before you make the
installation, then restore instead of starting it:

    sudo install -d -o "$USER" /srv/mikao /srv/mikao-backups
    mkdir -p /srv/mikao/secrets/key
    install -m 600 <copy of the key file> /srv/mikao/secrets/key/mikao.key
    ~/mikao/deploy/production/init.sh /srv/mikao mikao.example
    ~/mikao/deploy/production/restore.sh /srv/mikao <backup>

A restore brings back what was true at the time of the backup:

- Users who were deleted or disabled since are back, and so are old
  passwords and roles. Look through the list of users.
- The second login step of each user is as it was. Recovery codes that were
  used since work again, and those made since do not. Users who have turned
  the step on since have only their password again, and should set it up
  anew. For those who turned it off since, or set up another app, it is on
  with the app from before. If they no longer have that or its recovery
  codes, turn the step off for them, as
  [below](#troubleshooting). Tell your users to look, and to make new
  recovery codes. A code from an app that was used right before the restore
  could be used once more, but only until it expires, after a minute or so.
- Connections that were removed since are back. If the server let mikao
  revoke their access tokens, they become invalid when they are used.
  Mastodon and yojo-art allow that, and Misskey since 2026.9.0; Sharkey and
  misskey.io do not. There, and wherever revoking failed, a removed
  connection works again. The same goes for access tokens that were replaced.
  Tell your users to look through their connections, and to delete the tokens
  they do not want in the settings of the server.
- Connections made since are gone, while their access tokens stay valid
  until their owners revoke them on the server.
- Scheduled posts may have been sent, changed or cancelled since. mikao
  holds these back until their authors decide; every page shows them how
  many there are. On a fresh host it holds back all scheduled posts, as
  nothing tells what has become of them. Tell your users to look, or their
  posts are never sent. If you restore in another way than with
  `restore.sh`, such as from an image of the disk, mikao cannot know, and
  may post notes again.
- All sessions are ended.

If the key file is lost for good, make the installation without it, which
makes a new one, and use `restore.sh --abandon-keys`. That restores
everything else. The owners then have to give their connections new access
tokens.

Users with a second login step still need one, as whoever knows their
password could get in otherwise. But mikao cannot check the codes of their
apps any more. They log in with a recovery code, turn the step off with
another one, and set it up again. For users without recovery codes, turn it
off [as below](#troubleshooting).

## Replacing the encryption key

Do this if somebody may have seen the key file. mikao keeps running.

    cd /srv/mikao
    docker compose run --rm tool key add
    docker compose run --rm tool key rotate

The second command tells which key is no longer used. Older backups still
need that one. Once you no longer need them, delete its line from
`secrets/key/mikao.key`. Then replace your copy of the key file.

If somebody may have seen the database **and** the key file, a new key
does not help: they have the access tokens, also old ones that a server did
not let mikao revoke. The owners must revoke those on their servers and
connect their accounts again. They also have the secrets of the
authenticator apps, so users with a second login step should turn it off
and set it up again.

## Replacing the database password

Only containers can reach PostgreSQL, so this is rarely needed.

    rm /srv/mikao/secrets/database-password
    ~/mikao/deploy/production/init.sh /srv/mikao mikao.example
    cd /srv/mikao
    docker compose up --detach --wait --force-recreate postgres
    docker compose exec -T postgres psql --username=postgres <<'END'
    \set password `cat /run/secrets/database-password`
    ALTER ROLE mikao PASSWORD :'password';
    END
    docker compose up --detach --wait --force-recreate

`init.sh` makes only what is missing, here a new password.

## Troubleshooting

`docker compose ps` shows what runs, and `docker compose logs mikao` what
it says. The other names are `caddy`, `renderer`, `postgres`, `redis` and
`migrate`. Each container keeps at most 50 MB of logs.

**The browser reports an invalid certificate, or none.**
See `docker compose logs caddy`. Usually the host name does not point to
the host, or a firewall blocks port 80 or 443. Caddy tries again by
itself. Keep the volume `mikao_caddy`: certificate authorities limit how
often you can get a certificate for the same name.

**A port is already allocated.** Something else uses port 80 or 443. See
[Behind your own reverse proxy](#behind-your-own-reverse-proxy).

**"Pool overlaps with other one on this address space".** The network
`MIKAO_NET` in `.env` is in use. Choose other numbers there, such as
`10.99.7`, then run `docker compose down` and start mikao again. Do the
same if the host can no longer reach something with such an address.

**The network cannot be created because of IPv6.** The host's kernel has
IPv6 turned off. Turn it on, even if the host has no IPv6 address. mikao
needs it so that it can tell clients apart.

**mikao restarts again and again.** Its log ends with the reason:

- *the key file is missing* or *lacks a key*: put your copy back in place.
  Do not make a new one; it cannot decrypt anything.
- *the key file ... is open to others*: `chmod 600` it. After copying it
  as another user, also make it belong to `MIKAO_USER` in `.env`.
- *the database schema is newer than this mikao*: the sources are older
  than those that ran last. Check out the newer version, or restore the
  backup from before the upgrade.
- *password authentication failed*: `secrets/database-password` is not the
  one PostgreSQL was set up with. Follow
  [Replacing the database password](#replacing-the-database-password).

**mikao does not start and `migrate` has failed.** See
`docker compose logs migrate` and [Upgrading](#upgrading).

**Everybody is told to wait because of failed logins, or all sessions
show the same address.** mikao does not see where requests come from. If
its log says that `X-Forwarded-For` was ignored, `MIKAO_TRUSTED_PROXIES`
lacks the address it names. If not, your proxy does not send the header.

**Pages appear a moment late.** The renderer is down, so browsers render
the pages. See `docker compose logs renderer`. If it hangs it ends itself
after about ten seconds, and Docker starts it again.

**A container is "unhealthy".** Docker shows this but does nothing about
it. `docker compose restart <name>` does.

**Somebody forgot their password.** An administrator can reset it. If
nobody can log in any more:

    docker compose exec mikao mikao user reset-password alice

**Somebody lost their authenticator app.** They can log in with a recovery
code. Without one, an administrator who may reset their password can turn
the second login step off, on the page of the user. If it is the last
superadmin, or nobody else can log in:

    docker compose exec mikao mikao user disable-totp alice

Make sure that it is really they who ask. Resetting the password does not
turn it off.

**Codes from the app are refused.** Each works once, so wait for the next.
If all are refused, the clock of the phone or of the host is wrong. `date`
shows that of the host. If the host's clock was ahead and has been set
back, codes are refused until it has caught up; recovery codes work. If the
settings of the user say that mikao has lost what it shares with the app,
its encryption key was given up: see [Restoring](#restoring).
