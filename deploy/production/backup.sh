#!/bin/sh
# usage: backup.sh <directory of the installation> <directory for backups>
#
# Writes the database into a new file and prints its name. mikao may be
# running or not.
#
# The file has all that mikao stores but the key file, without which the
# access tokens and the secrets of authenticator apps in it are of no use.
# Never keep the two in one place.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
if [ $# -ne 2 ]; then
	echo "usage: backup.sh <directory of the installation> <directory for backups>" >&2
	exit 2
fi
umask 077
mkdir -p "$2"
backups=$(cd "$2" && pwd -P)
enter "$1"
case $backups/ in
"$(pwd -P)"/secrets/*)
	echo "backup: a backup must not be kept with the key file" >&2
	exit 2
	;;
esac

file=$backups/mikao-$(date -u +%Y%m%dT%H%M%SZ).dump
tmp=$(mktemp "$backups/.mikao-backup-XXXXXX")
trap 'rm -f "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

# Not a newer PostgreSQL, if the sources have changed since it started.
docker compose up --detach --wait --no-recreate postgres 2>/dev/null || {
	echo "backup: PostgreSQL does not run" >&2
	exit 1
}
postgres pg_dump --dbname=mikao --format=custom >"$tmp"
# Reads all of it, so that a damaged one is noticed today.
postgres pg_restore --file=/dev/null <"$tmp"
sync "$tmp"
# Fails if the name exists.
ln "$tmp" "$file"
echo "$file"
