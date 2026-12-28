#!/bin/sh
# usage: upgrade.sh <directory of the installation> <directory for backups>
#
# Replaces the running mikao with the one of these sources, after a backup.
# mikao is down from the backup until the end.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
if [ $# -ne 2 ]; then
	echo "usage: upgrade.sh <directory of the installation> <directory for backups>" >&2
	exit 2
fi
mkdir -p "$2"
backups=$(cd "$2" && pwd)
enter "$1"

# What to go back to. git takes this for the name of a commit.
before=$(docker compose exec -T mikao mikao version 2>/dev/null) || before=
before=${before#mikao }
running=$(docker compose ps --quiet --status running mikao)

build
# So that the backup has everything.
docker compose stop mikao
if ! backup=$("$here/backup.sh" "$PWD" "$backups"); then
	[ -z "$running" ] || docker start $running >/dev/null || :
	echo "upgrade: no backup, so the upgrade was not begun" >&2
	exit 1
fi
echo "upgrade: the backup is $backup"

if ! docker compose run --rm -T migrate ||
	# All of them, for changes in files that Compose does not look into.
	! docker compose up --detach --wait --force-recreate; then
	cat >&2 <<-END
		upgrade: failed, see above. mikao may be down. To go back to the version
		from before (${before:-unknown, since mikao was not running}), check out its sources and run
		upgrade:   $here/restore.sh $PWD $backup
	END
	exit 1
fi
echo "upgrade: done"
