#!/bin/sh
# usage: drill.sh <directory of the installation> <backup>
#
# Proves that a backup can be restored with the key file of this
# installation: it loads it into a PostgreSQL of its own, brings it up to
# date and decrypts every access token and every secret of an authenticator
# app or of an application at a Mastodon server. Then it removes all of that. The installation is not touched, and
# nothing connects to the internet.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
if [ $# -ne 2 ]; then
	echo "usage: drill.sh <directory of the installation> <backup>" >&2
	exit 2
fi
backup=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
enter "$1"

umask 077
# These go before what .env says.
MIKAO_DIR=$(mktemp -d "$PWD/drill-XXXXXX")
COMPOSE_PROJECT_NAME=mikao-$(basename "$MIKAO_DIR" | tr '[:upper:]' '[:lower:]')
# Always a volume of its own. If .env names a directory, that is the one
# of the running PostgreSQL.
MIKAO_POSTGRES_DATA=postgres
export MIKAO_DIR COMPOSE_PROJECT_NAME MIKAO_POSTGRES_DATA
cleanup() {
	status=$?
	trap - EXIT
	trap '' HUP INT TERM
	docker compose --profile tool down --volumes --timeout 5 >/dev/null 2>&1 || {
		echo "drill: could not remove the project $COMPOSE_PROJECT_NAME" >&2
		status=1
	}
	rm -rf "$MIKAO_DIR"
	exit "$status"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
# With the owners, if this is root.
cp -Rp secrets "$MIKAO_DIR/"

load "$backup" mikao_drill
missing=$(missing_keys mikao_drill)
if [ -n "$missing" ]; then
	echo "drill: failed, the key file lacks these keys:" >&2
	echo "$missing" >&2
	exit 1
fi
# Encrypting everything with a new key takes decrypting it first.
mikao_on mikao_drill key add 2>/dev/null
mikao_on mikao_drill key rotate 2>/dev/null
users=$(sql mikao_drill --command="SELECT count(*) FROM users")
connections=$(sql mikao_drill --command="SELECT count(*) FROM connections")
echo "drill: passed; the backup has $users users and $connections connections"
