# What the scripts beside this file share.

# Goes to the directory of an installation.
enter() {
	cd "$1"
	if [ ! -e .env ] || [ ! -d secrets/key ]; then
		echo "$1 is not a directory made by init.sh" >&2
		exit 2
	fi
}

# Builds the images from these sources.
build() {
	MIKAO_VERSION=$(git -C "$here" describe --tags --always --dirty 2>/dev/null) ||
		MIKAO_VERSION=unknown
	export MIKAO_VERSION
	# The containers read these as users of their own, but a strict umask
	# makes git write them for their owner alone.
	find "$here/Caddyfile" "$here/postgres-init.sql" ! -perm -004 -exec chmod a+r {} +
	docker compose --profile tool build --quiet
}

# Runs a program of PostgreSQL as its superuser, who needs no password
# within the container.
postgres() {
	program=$1
	shift
	docker compose exec -T --user postgres postgres "$program" --username=postgres "$@"
}

sql() {
	database=$1
	shift
	postgres psql --dbname="$database" --quiet --no-align --tuples-only \
		--set=ON_ERROR_STOP=1 "$@"
}

# Runs mikao with a database of another name.
mikao_on() {
	database=$1
	shift
	docker compose run --rm -T --env "MIKAO_DATABASE_URL=postgres://mikao@postgres/$database" tool "$@"
}

# Loads the dump $1 into the new database $2 and brings it up to date.
load() {
	docker compose up --detach --wait postgres
	sql postgres --command="DROP DATABASE IF EXISTS $2" 2>/dev/null
	sql postgres --command="CREATE DATABASE $2 OWNER mikao"
	postgres pg_restore --dbname="$2" --no-owner --role=mikao \
		--single-transaction --exit-on-error <"$1"
	# It may be from an older mikao. A newer one is refused here.
	mikao_on "$2" migrate
}

# Prints the ids of the keys that connections in a database need and the
# key file lacks.
missing_keys() {
	listed=$(mikao_on "$1" key list)
	echo "$listed" | awk '$2 == "missing" { print $1 }'
}
