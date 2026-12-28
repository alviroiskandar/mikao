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
