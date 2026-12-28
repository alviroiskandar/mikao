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
