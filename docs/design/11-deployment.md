# 11. Deployment

`deploy/production/` has a stack for Docker Compose and the scripts to
run it; [setup.md](../setup.md) is the guide. Sources and installation
are apart: `init.sh` makes a directory with the settings and secrets,
whose `.env` names the Compose files here. So an upgrade changes only
sources, and a clean-up of the sources deletes no key.

## Containers

    internet --> caddy --> mikao --> internet (Misskey)
                             |-----> renderer
                             |-----> redis
                             +-----> postgres <-- migrate, tool

- `compose.yaml` has everything but the entrance.
  `compose.caddy.yaml` adds Caddy
  ([decision](decisions/2026-12-28-caddy.md)), `compose.port.yaml`
  instead a port on 127.0.0.1 for a proxy that the host has already.
- Each line is a network of its own. Only the two that touch the internet
  lead outside, so the renderer, Redis and PostgreSQL reach nothing and
  not each other. Only the entrance publishes ports.
- Every container runs without root, capabilities or a writable file
  system, cannot gain privileges, and has limits for memory, processes
  and logs.
- PostgreSQL's superuser has no password and so cannot log in over the
  network. mikao's own user owns its database and nothing else.
- Other images are pinned by digest. mikao's are built from the sources,
  since these don't know where they are hosted.

## Secrets

- mikao runs as the owner of the key file, who is whoever ran `init.sh`,
  or the user of the image if that was root. The owner can thus copy and
  edit the file without becoming root, and nobody else can read it.
- The server sees the directory of the key file read-only. The service
  `tool` can write it, and reaches neither Misskey nor Redis.
- `init.sh` makes the key, and no start does: a new key in place of a lost
  one would hide the loss.
- PostgreSQL and mikao read the database password as different users.
  Compose mounts such a file with the mode it has, so everybody may read
  it, in a directory which only its owner may enter.

## Addresses of clients

mikao believes exactly one address, that of its proxy
([decision](decisions/2026-12-28-fixed-proxy-address.md)). Caddy replaces
`X-Forwarded-For`, whatever the client sent.

The network at the entrance has IPv6, even on hosts without. Otherwise
Docker accepts connections over IPv6 itself and passes them on under an
address of its own, and all their users count as one client.

## Logs of the proxy

Caddy logs requests in two places: the access log, and errors if mikao
does not answer. Both leave out the query of every URL, and the headers
`Referer` and `Location`, because of the return page of MiAuth
([section 4](04-misskey-accounts.md)). nginx cannot leave the query out of
its error log, so the example turns that off for this page.

## Health

The health checks tell `docker compose up --wait` when to go on, and
people what is wrong. Docker restarts only what has ended. mikao ends if
it cannot start, and the renderer if it is stuck
([section 2](02-architecture.md)).

## Upgrades

`upgrade.sh` builds, stops mikao, makes a backup, migrates and starts.
mikao is stopped before the backup, so that nothing is written that a
restore would lose. It gets a minute to finish what it is sending, which
matters for scheduled posts ([section 7](07-scheduler.md)). Each migration is one transaction, but if a later one
fails, the earlier ones stay, and neither the old nor the new mikao runs
on such a schema. The way back is always the backup.

With a plain `docker compose up`, `migrate` runs while the old mikao does,
and if it fails, the old one goes on running.

## Backups

- `backup.sh` writes one file and reads it completely once.
- `restore.sh` loads it into a new database, updates that, and checks that
  the key file has every key it needs. Only then do the two databases
  change their names. The old one is kept until the next restore, since
  the backup may be the wrong one. It ends all sessions, since some of
  them had been ended after the backup, and empties Redis.
- Of what is stored for Mastodon servers, the applications stay good, as
  servers never forget them, and a connection whose token was replaced or
  revoked since becomes invalid with its next use, as with Misskey.
  `restore.sh` deletes approvals that were not completed: each is good for one
  use, which may have been made since. An application that was registered
  after the backup is lost. mikao registers another one, and its tokens can
  only be revoked in the settings of the server.
- Scheduled posts of the backup may have been sent, changed or cancelled
  since. `restore.sh` makes them unknown, so that their owners decide,
  unless the database that it replaces has them just like that
  ([decision](decisions/2026-12-28-restored-scheduled-posts.md)). It does so
  after mikao has stopped, which may be sending some until then.
- `drill.sh` does the same in a project of its own that has only
  PostgreSQL, and replaces the encryption key there, which takes
  decrypting everything, the secrets of authenticator apps and of applications at Mastodon
  servers included. No server runs in it, because one would act on
  what is in the backup.

## Test

`make test-production` follows the guide under a random project name, on
ports that Docker picks on 127.0.0.1, with certificates from an
authority of Caddy's own. It changes nothing else about the stack. It
logs in over HTTPS from the host and from another container, lets the
renderer hang and a migration fail, loses the installation and restores
it, and looks for secrets in the logs. Scheduled posts are sent, changed
and cancelled between a backup and its restore. One user has a second login
step, which has to survive all of that, also without the key file. The variant for another
proxy runs behind the nginx example. Both proxies have to pass on a file
of some megabytes, and the stream of an open page. The test needs Python
on the host, and takes some minutes, so it is not part of `make ci`.

Not covered: a certificate from a public authority, clients over IPv6
from outside the host, HTTP/3, a new major version of PostgreSQL, and an
installation made by root.
