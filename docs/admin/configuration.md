# Configuration

What can be set, where, and what happens if it is wrong:

- [The `.env` of an installation](#the-env-of-an-installation) is where
  you change something on a host that was set up as
  [the setup guide](../setup.md) says.
- [Variables of mikao](#variables-of-mikao) are what the program itself
  reads. The Compose files set most of them for you.
- [Variables of the renderer](#variables-of-the-renderer) and of
  [the development stack](#the-env-of-the-development-stack).
- [System settings](#system-settings) are in the database. Superadmins
  change them while mikao runs.

`make ci` compares the tables here with the sources.

## Making a change take effect

Everything but the system settings and the key file is read when a
container starts.

| Changed                               | Run in the directory of the installation |
|---------------------------------------|------------------------------------------|
| `.env`, or a Compose file             | `docker compose up --detach --wait`      |
| a file that a `_FILE` variable names  | `docker compose up --detach --wait --force-recreate mikao` |
| the key file                          | nothing, see [`MIKAO_KEY_FILE`](#mikao_key_file) |
| a system setting                      | nothing                                  |

`docker compose restart` does **not** apply a change of `.env`: the
container keeps the variables it was made with. And `up` alone does not
notice that the content of a secret file has changed.

If a value is not valid, mikao does not start and its log names the
variable:

    $ docker compose logs mikao
    mikao-1  | mikao: MIKAO_TRUSTED_PROXIES: "proxy" is not an address like 192.0.2.1 or a network like 192.0.2.0/24

## The `.env` of an installation

`init.sh` writes this file, and `docker compose` reads it. The file
decides nothing else: a variable of mikao that is not in this table has
no effect there. To set one of those, write a Compose file of your own
and add its path to `COMPOSE_FILE`, as
[the example of the proxy](README.md#servers-that-block-yours) does.

What the shell has in its environment goes before `.env`. The scripts in
`deploy/production` use that, and so does `docker compose`.

| Variable                | Default         | Required | From `init.sh` |
|-------------------------|-----------------|----------|----------------|
| `COMPOSE_PROJECT_NAME`  | that of the directory | no | yes            |
| `COMPOSE_FILE`          | none            | yes      | yes            |
| `MIKAO_DIR`             | none            | yes      | yes            |
| `MIKAO_DOMAIN`          | none            | yes      | yes            |
| `MIKAO_NET`             | none            | yes      | yes            |
| `MIKAO_USER`            | none            | yes      | yes            |
| `MIKAO_LOG_LEVEL`       | `info`          | no       | yes            |
| `MIKAO_POSTGRES_DATA`   | `postgres`      | no       | no             |
| `MIKAO_HTTP_PORT`       | `80`            | no       | no             |
| `MIKAO_HTTPS_PORT`      | `443`           | no       | no             |
| `CADDY_OPTIONS`         | none            | no       | no             |
| `MIKAO_PORT`            | `8080`          | no       | no             |
| `MIKAO_TRUSTED_PROXIES` | `${MIKAO_NET}.1` | no      | no             |
| `MIKAO_IMAGE`           | `mikao`         | no       | no             |
| `MIKAO_VERSION`         | `unknown`       | no       | no             |
| `GOMAXPROCS`            | none            | no       | no             |

If a required one is missing, `docker compose` stops with "required
variable ... is missing a value: run init.sh first" and changes nothing.

### `COMPOSE_PROJECT_NAME`

The name before those of the containers, networks and volumes. `init.sh`
writes `mikao`, or what its own environment has.

**Never change it later.** With another name, Compose makes a new, empty
database beside the old one, which looks as if all data were lost. The
data is still in the volume of the old name; put that name back.

### `COMPOSE_FILE`

The absolute paths of the Compose files, separated by colons: first
`compose.yaml`, then `compose.caddy.yaml` or `compose.port.yaml`, then
your own. Later files change what earlier ones say. If you move the
sources, change it. Run `docker compose down` **before** you change
between Caddy and a proxy of your own, or the network of the one is in
the way of the other.

### `MIKAO_DIR`

The absolute path of the installation, which has `secrets/`. If it is
wrong, the containers do not start, since the key file or the password
is not found.

### `MIKAO_DOMAIN`

The host name under which browsers reach mikao, in lower case, without
`https://` and without a port. Caddy gets a certificate for it, and
mikao gets [`MIKAO_ORIGIN`](#mikao_origin) from it.

If it is wrong, there is no certificate, and nobody can connect an
account by approving mikao, as the server sends the browser to the wrong
address. After a change of the name everybody has to log in again,
since the cookie belongs to the old one. Connected accounts stay.

### `MIKAO_NET`

The first three numbers of a network of eight addresses, such as
`10.99.7`, for mikao and its proxy. `init.sh` picks one at random. It
must not be in use on the host or in what the host has to reach. Run
`docker compose down` before you change it.

### `MIKAO_USER`

`<uid>:<gid>` of the owner of `secrets/key/mikao.key`, by number. mikao
runs as this user. `init.sh` writes who runs it, or `65532:65532` for
root. With another user mikao cannot read the key file and does not
start. Do not use 0, which is root.

### `MIKAO_POSTGRES_DATA`

A volume, or the absolute path of a directory that belongs to the user
999. Set it before the first start only. If you change it later,
PostgreSQL begins with an empty database; the old data stays where it
was.

### `MIKAO_HTTP_PORT`

The port for plain HTTP, or `<address>:<port>`. Read with Caddy only,
like the next two. Certificate authorities come to port 80 or 443 of the
host name, so another port needs something in front that passes these
on.

### `MIKAO_HTTPS_PORT`

The same for HTTPS and HTTP/3. People must still reach mikao at port
443: mikao tells servers to send browsers back to
`https://<MIKAO_DOMAIN>`, without a port.

### `CADDY_OPTIONS`

Further [global options](https://caddyserver.com/docs/caddyfile/options)
of Caddy, such as `email admin@mikao.example`. If Caddy does not
understand them it does not start, and mikao cannot be reached.

### `MIKAO_PORT`

The port on `127.0.0.1` for your own reverse proxy. Read with
`compose.port.yaml` only.

### `MIKAO_IMAGE`

The name of the images, the renderer's with `-renderer` behind it. Two
installations of different versions on one host need different ones, or
each upgrade changes the image of the other.

### `MIKAO_VERSION`

What `mikao version` prints. The scripts set it from git when they
build; there is no use in setting it.

### `GOMAXPROCS`

How many CPUs the compiler uses while the images are built, all by
default. It does not limit mikao itself.

## Variables of mikao

The program `mikao` reads these. In an installation, "Production" is
what the Compose files set. "not set" can only be changed with a Compose
file of your own, and the others should be left as they are.

| Variable                       | Default          | Required | Production                      |
|--------------------------------|------------------|----------|---------------------------------|
| `MIKAO_DATABASE_URL`           | none             | yes      | `postgres://mikao@postgres/mikao` |
| `MIKAO_DATABASE_PASSWORD`      | none             | no       | not set                         |
| `MIKAO_DATABASE_PASSWORD_FILE` | none             | no       | `/run/secrets/database-password` |
| `MIKAO_KEY_FILE`               | none             | by `serve` | `/keys/mikao.key`             |
| `MIKAO_REDIS_URL`              | none             | no       | `redis://redis:6379`            |
| `MIKAO_REDIS_PASSWORD`         | none             | no       | not set                         |
| `MIKAO_REDIS_PASSWORD_FILE`    | none             | no       | not set                         |
| `MIKAO_ORIGIN`                 | none             | no       | `https://${MIKAO_DOMAIN}`       |
| `MIKAO_TRUSTED_PROXIES`        | none             | no       | the address of the proxy        |
| `MIKAO_LISTEN`                 | `127.0.0.1:8080` | no       | `:8080`                         |
| `MIKAO_RENDERER_URL`           | none             | no       | `http://renderer:3000`          |
| `MIKAO_LOG_LEVEL`              | `info`           | no       | `${MIKAO_LOG_LEVEL}`            |
| `MIKAO_MISSKEY_PROXY`          | none             | no       | not set                         |
| `MIKAO_MISSKEY_PROXY_FILE`     | none             | no       | not set                         |
| `MIKAO_MISSKEY_PROXY_HOSTS`    | none             | no       | not set                         |
| `MIKAO_DEV_MISSKEY_HOSTS`      | none             | no       | not set; **development only**   |
| `MIKAO_OPERATOR`               | none             | no       | not set                         |
| `SUDO_USER`                    | none             | no       | not set                         |

`mikao serve`, `mikao migrate` and the commands that need the database
read all of these but the last two, which only commands read. They
refuse to run if one is not valid, even one that they do not use.
`mikao healthcheck` reads only `MIKAO_LISTEN`; `mikao key create` and
`mikao key add` only `MIKAO_KEY_FILE`; `mikao version` none. Run
commands with the same variables as the server, or they work on
something else.

An empty variable is the same as one that is not set.

### Secrets and `_FILE`

A password can be in the variable, or in a file that the variable with
`_FILE` names. Use the file: variables show in `docker inspect`. The
file holds only the password; line ends after it are ignored. The user
mikao runs as must be able to read it. These are errors: both are set,
the file cannot be read, or it is empty.

### `MIKAO_DATABASE_URL`

`postgres://<user>@<host>:<port>/<database>`, with
[parameters](https://www.postgresql.org/docs/current/libpq-connect.html#LIBPQ-PARAMKEYWORDS)
if needed. A password in it is refused, as errors and logs quote the
URL. The database must use UTF-8.

If PostgreSQL is on another host, add `?sslmode=verify-full`. Without a
`sslmode`, mikao goes on without encryption if the server offers none.

For what the URL leaves out, the driver takes PostgreSQL's own
variables, such as `PGHOST`, `PGSSLMODE` or `PGSSLROOTCERT`. It does not
do that for the password.

### `MIKAO_DATABASE_PASSWORD`

Also `MIKAO_DATABASE_PASSWORD_FILE`. The password for the database, if
it asks for one. If it is wrong, the log says "password authentication
failed". To change it, see
[Replacing the database password](../setup.md#replacing-the-database-password):
the variable alone does not change it in PostgreSQL.

### `MIKAO_KEY_FILE`

The path of the file with the keys that encrypt access tokens and the
secrets of authenticator apps. Whoever has it and the database has every
connected account. See [Encryption keys](README.md#encryption-keys) for
what is in it, and what is lost without it.

- `mikao serve` does not start if the file is missing, lacks a key that
  is needed, or is open to others. The mode must be 600, or 640 for a
  group.
- mikao reads it again whenever it encrypts something or meets a key it
  does not know, so a new key needs no restart. For the same reason,
  name a file in a directory that is mounted, not a mounted file:
  `mikao key add` replaces the file.
- A running server remembers the keys if the file is gone, but does not
  start again, and cannot encrypt anything new. If the file is there and
  lacks a key, it forgets that one as soon as it reads the file.

### `MIKAO_REDIS_URL`

`redis://<host>:<port>`, or `rediss://` for TLS, without a password or
parameters. A path such as `/1` chooses a database. Redis holds a cache
and counters, nothing that must not be lost.

Without it mikao works, but forgets failed logins when it restarts, and
does not cache profiles. If the server uses Redis and a command does
not, the server hears only later what the command has changed. Whoever
can reach Redis sees whom users look at, so it must be reachable by
mikao only.

### `MIKAO_REDIS_PASSWORD`

Also `MIKAO_REDIS_PASSWORD_FILE`. The password for Redis, if it asks for
one. If it is wrong, mikao runs as if Redis were down, and says so in
its log.

### `MIKAO_ORIGIN`

The scheme and host, and the port if it is not the default, under which
browsers reach mikao, such as `https://mikao.example`. It must be HTTPS
except on localhost, since browsers do not keep the session's cookie
otherwise. Used by `mikao serve`: servers send browsers back there after
an approval, search engines are told to use it, and authenticator apps
show its host.

If it is not set, mikao takes what the browser says for the approval,
and the rest is left out. If it names the wrong host, connecting
accounts ends on a page that is not there.

### `MIKAO_TRUSTED_PROXIES`

The reverse proxies whose `X-Forwarded-For` is believed: addresses or
networks such as `192.0.2.0/24`, separated by commas. Used by `mikao
serve`. The setup guide says
[what your proxy must do](../setup.md#behind-your-own-reverse-proxy).

- **Too few:** all users count as one client. A stranger's failed logins
  then keep everybody out for a while, and all sessions show the address
  of the proxy. The log has a warning with the address that is missing.
- **Too many:** whoever connects from a listed address can claim any
  address, which gets around the limit of failed logins and falsifies
  the audit log. A network of all addresses is refused.

In `.env` it is read with `compose.port.yaml` only. With Caddy it is
fixed to Caddy's address, `${MIKAO_NET}.2`, and a value in `.env` has no
effect.

### `MIKAO_LISTEN`

`<address>:<port>` for the web server, or `:<port>` for all addresses.
mikao speaks plain HTTP there, so only the reverse proxy may reach it.
`mikao healthcheck` asks at the same address, so both need the same
value.

### `MIKAO_RENDERER_URL`

The scheme, host and port of the renderer. Used by `mikao serve`.
Without it, or if the renderer is down, browsers render the pages, which
then appear a moment later. The renderer gets the private notes that a
page shows, so it must be your own and on a private network.

### `MIKAO_LOG_LEVEL`

`debug`, `info`, `warn` or `error`: the least severe level that `mikao
serve` logs. Commands do not use it.

### `MIKAO_MISSKEY_PROXY`

Also `MIKAO_MISSKEY_PROXY_FILE`. The URL of a proxy,
`socks5://<user>:<password>@<host>:<port>`, for servers that refuse
yours; user and password can be left out, the port cannot. It is used
for servers of any kind, not only Misskey. The URL has a password, so
use the file. How to set it up is in
[Servers that block yours](README.md#servers-that-block-yours).

| Begins with | The proxy                                         |
|-------------|---------------------------------------------------|
| `socks5://` | speaks SOCKS5                                     |
| `http://`   | is an HTTP proxy                                  |
| `https://`  | is an HTTP proxy with TLS and a valid certificate |

An HTTP proxy must allow the method `CONNECT` to IP addresses, as mikao
looks up the names of the servers itself. What mikao sends to the servers
is encrypted in any case. Only `https://` also encrypts the way to the
proxy, and with it the password of the proxy.

It needs `MIKAO_MISSKEY_PROXY_HOSTS`, and the other way around. The
variables `HTTP_PROXY` and `HTTPS_PROXY` are ignored.

### `MIKAO_MISSKEY_PROXY_HOSTS`

The servers to reach through that proxy: host names, with a port if it
is not 443, separated by commas. All others are reached directly. If the
proxy fails, these servers cannot be reached. If such a server runs
Mastodon and has its streams on another host, these go through the proxy
too.

If one of them is not a public host name, `mikao serve` and commands do
not start. `mikao migrate` does not look at that.

### `MIKAO_DEV_MISSKEY_HOSTS`

**For development only.** Servers as `<host>:<port>`, separated by
commas, that may use plain HTTP and have any address.

Never set it in production. Users choose the servers that mikao connects
to, and this lifts the rules that keep them from services inside your
network, such as a database or a router. Over plain HTTP, whoever is on
the way reads the access tokens. `mikao serve` warns at every start
while it is set.

### `MIKAO_OPERATOR`

Who runs a command, for the audit log: at most 64 printable characters.
Give it with the command, as
[the guide](README.md#before-you-begin) shows. It proves
nothing, as anybody who can run commands can set it. If it is not set,
`SUDO_USER` counts, which sudo sets.

### Other variables

`TZ`, such as `Asia/Tokyo`, is the time zone in which commands print
times and read those of `mikao schedule` without an offset. The
containers use UTC:

    docker compose exec -e TZ=Asia/Tokyo mikao mikao audit list

`SSL_CERT_FILE` replaces the certificate authorities that mikao
believes. Use it only for tests.

## Variables of the renderer

| Variable        | Default     | In the image |
|-----------------|-------------|--------------|
| `RENDERER_HOST` | `127.0.0.1` | `0.0.0.0`    |
| `RENDERER_PORT` | `3000`      | not set      |

None is required. The renderer reads them when it starts.

### `RENDERER_HOST`

The address the renderer listens on. It asks nobody for a password, so
only mikao may reach it.

### `RENDERER_PORT`

Its port. `MIKAO_RENDERER_URL` and the health check in the Compose file
must name the same one, or browsers render every page.

The Compose files also give Node.js `NODE_OPTIONS`, which limits its
memory to what the container may have.

## The `.env` of the development stack

`make up` copies `.env.example` to `.env` in the top directory. Never
use that stack for an installation: it runs without a proxy, and
publishes the database and Redis on ports of the host, the latter
without a password.

| Variable                  | In `.env.example` | Without it |
|---------------------------|-------------------|------------|
| `POSTGRES_PASSWORD`       | `generate`        | an error   |
| `MIKAO_PORT`              | `0`               | `0`        |
| `POSTGRES_PORT`           | `0`               | `0`        |
| `REDIS_PORT`              | `0`               | `0`        |
| `MIKAO_LOG_LEVEL`         | `info`            | `info`     |
| `MIKAO_DEV_MISSKEY_HOSTS` | none              | none       |
| `MIKAO_ORIGIN`            | none              | none       |
| `MIKAO_TRUSTED_PROXIES`   | none              | none       |

The last four are [those of mikao](#variables-of-mikao). `make up`
replaces `generate` with a random password; PostgreSQL takes it only
when it starts with an empty volume. The ports are on `127.0.0.1`, and
with 0 Docker picks a free one. The variables of tests are in
[Development](../design/10-development.md).

## System settings

Only superadmins and the command line may read or change them, on the
page `/admin/settings` or with `mikao settings`. A change takes effect
with the next account that somebody connects; nothing has to be
restarted. The audit log keeps the old and the new value.

They are about **new** connections only, those of superadmins and of the
command line included. What is connected already goes on working: to end
that,
[disable or remove the connections](README.md#connections-of-others).

| Setting                | Default | Allowed values |
|------------------------|---------|----------------|
| `new-connections`      | `true`  | `true` or `false` |
| `allowed-servers`      | `any`   | `any`, or a list of servers |
| `connections-per-user` | `20`    | 1 to 1000 |

    $ mikao settings set connections-per-user 5
    Name:    connections-per-user
    Value:   5
    Before:  20

`mikao settings reset <setting>` brings the default back. That is also
the way out if a stored value cannot be read. Until then nobody can
connect accounts, and the pages of settings and of connections fail.

### `new-connections`

Whether users may connect further accounts at all.

### `allowed-servers`

The servers on which users may connect accounts, as host names or URLs,
separated by spaces. Servers of any kind count, by the host name of
their web pages. A name does not include its subdomains. The list is
replaced as a whole, so name all of them:

    $ mikao settings set allowed-servers misskey.example.com misskey.example.net
    Name:    allowed-servers
    Value:   https://misskey.example.com https://misskey.example.net
    Before:  any

By default, anybody who has a user here can have mikao connect to any
public server.

### `connections-per-user`

How many connections a user may have. Disabled and invalid ones count.
Users who have more than a new limit keep them. A connection takes
little in the database, but the cache in Redis has 128 MB for all.
