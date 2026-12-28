#!/bin/sh
# usage: restore.sh [--yes] [--abandon-keys] <directory of the installation> <backup>
#
# Replaces the database with a backup, and builds and starts the mikao of
# these sources. Until the backup has been read completely and brought up
# to date, everything stays as it is. The database it replaces is kept
# under another name until the next restore, in case this was a mistake.
#
# --yes does not ask first. --abandon-keys is for a key file that is lost:
# the accounts that need it have to be connected again, and users with a
# second login step need a recovery code to log in.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
yes=
abandon=
while :; do
	case ${1-} in
	--yes) yes=yes ;;
	--abandon-keys) abandon=yes ;;
	*) break ;;
	esac
	shift
done
if [ $# -ne 2 ]; then
	echo "usage: restore.sh [--yes] [--abandon-keys] <directory of the installation> <backup>" >&2
	exit 2
fi
backup=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
if [ ! -r "$backup" ]; then
	echo "restore: cannot read $backup" >&2
	exit 2
fi
enter "$1"

if [ -z "$yes" ]; then
	printf 'Replace the database of %s with %s? Type yes: ' "$PWD" "$backup"
	read -r answer
	[ "$answer" = yes ] || exit 1
fi

build
stopped=
swapped=
cleanup() {
	status=$?
	trap - EXIT
	if [ -n "$swapped" ]; then
		[ "$status" = 0 ] ||
			echo "restore: the backup is in place, but mikao may be down; see above" >&2
		exit "$status"
	fi
	sql postgres --command="DROP DATABASE IF EXISTS mikao_restore" 2>/dev/null || :
	[ -z "$stopped" ] || docker start $stopped >/dev/null || :
	echo "restore: failed, the database is as it was" >&2
	exit "$status"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
load "$backup" mikao_restore

missing=$(missing_keys mikao_restore)
if [ -n "$missing" ] && [ -z "$abandon" ]; then
	echo "restore: secrets/key/mikao.key lacks these keys, which the backup needs:" >&2
	echo "$missing" >&2
	echo "restore: put the lines with them back; only if they are" >&2
	echo "restore: lost for good, use --abandon-keys" >&2
	exit 1
fi
for id in $missing; do
	mikao_on mikao_restore key abandon --yes "$id"
done
# Among them are some that have been ended since the backup.
sql mikao_restore --command="DELETE FROM sessions"
# Each is good for one use, which may have been made since.
sql mikao_restore --command="DELETE FROM oauth_approvals" \
	--command="DELETE FROM oauth_reservations"

# From here on it takes a moment only.
stopped=$(docker compose ps --quiet --status running mikao)
docker compose stop mikao
# Now that nothing is sent any more.
held=$(hold_scheduled_posts mikao mikao_restore)
# From the restore before this one.
sql postgres --command="DROP DATABASE IF EXISTS mikao_replaced" 2>/dev/null
# Fails while somebody else uses the database, such as a backup.
sql postgres --single-transaction \
	--command="ALTER DATABASE mikao RENAME TO mikao_replaced" \
	--command="ALTER DATABASE mikao_restore RENAME TO mikao"
swapped=yes
# What is cached belongs to the other database.
docker compose rm --stop --force redis
docker compose up --detach --wait --force-recreate
cat <<-END
	restore: done; everybody has to log in again
	restore: scheduled posts that wait until their authors decide: $held
	restore: The database from before is kept as mikao_replaced until the next
	restore: restore. docs/setup.md says how to go back to it or delete it.
END
