#!/bin/sh
# usage: init.sh [--own-proxy] <directory> <host name>
#
# Makes the directory of an installation, with its settings and secrets,
# and builds mikao. --own-proxy is for a host that has a reverse proxy
# already. What exists is never replaced, so it can run again.
set -eu
here=$(cd "$(dirname "$0")" && pwd)

entrance=caddy
if [ "${1-}" = --own-proxy ]; then
	entrance=port
	shift
fi
if [ $# -ne 2 ]; then
	echo "usage: init.sh [--own-proxy] <directory> <host name>" >&2
	exit 2
fi
case $2 in
'' | *[!a-z0-9.-]*)
	echo "init: \"$2\" is not a host name like mikao.example" >&2
	exit 2
	;;
esac
umask 077
mkdir -p "$1"
dir=$(cd "$1" && pwd)
domain=$2
case $here$dir in
*[!A-Za-z0-9/._+@-]*)
	echo "init: use paths without spaces and special characters" >&2
	exit 2
	;;
esac

random() {
	od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'
}

# Writes standard input to a file that does not exist, as a whole or not
# at all.
create() {
	cat >"$1.new"
	chmod "$2" "$1.new"
	mv "$1.new" "$1"
	echo "init: wrote $1"
}

# The containers run as whoever owns the key file. That must not be root,
# so then it is the user that mikao's image has.
if [ "$(id -u)" = 0 ]; then
	owner=65532:65532
else
	owner=$(id -u):$(id -g)
fi

if [ ! -e "$dir/.env" ]; then
	# Some network that is probably not in use. Docker takes its own from
	# 172.16.0.0/12 and 192.168.0.0/16.
	set -- $(od -An -N2 -tu1 /dev/urandom) # Two numbers.
	create "$dir/.env" 600 <<-END
		# The settings of this installation, for "docker compose" in this
		# directory. "docker compose up --detach --wait" applies a change.

		COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-mikao}
		# Your own additions can go into one more file at the end.
		COMPOSE_FILE=$here/compose.yaml:$here/compose.$entrance.yaml
		MIKAO_DIR=$dir

		# The host name under which browsers reach mikao.
		MIKAO_DOMAIN=$domain

		# The first three numbers of a small network for mikao and its proxy.
		# Change them if something else uses it.
		MIKAO_NET=10.$((64 + $1 % 64)).$2

		# Owner of secrets/key/mikao.key.
		MIKAO_USER=$owner

		# debug, info, warn or error
		MIKAO_LOG_LEVEL=info
	END
fi

# Other users of the host cannot enter these directories.
mkdir -p "$dir/secrets/key"
chmod 700 "$dir" "$dir/secrets" "$dir/secrets/key"

# mikao and PostgreSQL both read this one, as different users. So the mode
# lets everybody, and the directory above keeps the others out.
[ -e "$dir/secrets/database-password" ] ||
	random 24 | create "$dir/secrets/database-password" 444

[ "$(id -u)" != 0 ] || chown -R "$owner" "$dir/secrets/key"

. "$here/lib.sh"
enter "$dir"
build
if [ ! -e secrets/key/mikao.key ]; then
	docker compose run --rm --no-deps tool key create
fi
echo "init: done; now run \"docker compose up --detach --wait\" in $dir"
