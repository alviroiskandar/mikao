#!/bin/sh
# usage: with-test-servers.sh docker run <options> -- <image> <command>
#
# Runs a container beside a PostgreSQL and a Redis of its own, and
# removes all three however the run ends. The three share one network
# namespace that has nothing but a loopback interface: no port can
# collide with another run, nobody else reaches the servers, and there
# is no Docker network to clean up. It also means that the command has
# no internet access.
#
# POSTGRES_IMAGE and REDIS_IMAGE name the images. TEST_NETWORK names a
# Docker network to connect the three to, for tests that need what is
# there.
set -eu

# A killed script cannot clean up, so the servers also end by themselves
# after this many seconds.
lifetime=3600
start_timeout=120

random() {
	od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'
}

run=mikao-test-$(random 6)
child=

remove() {
	docker rm --force --volumes \
		"$run-command" "$run-redis" "$run-postgres" >/dev/null 2>&1 || :
}

cleanup() {
	status=$?
	trap - EXIT
	trap '' HUP INT TERM
	if [ -n "$child" ]; then
		# The container may not exist yet, so keep removing it until
		# the client that starts it has given up.
		(while :; do remove; sleep 0.2; done) &
		remover=$!
		wait "$child" 2>/dev/null || :
		# It inherited the ignored signals, hence KILL.
		kill -KILL "$remover" 2>/dev/null || :
		wait "$remover" 2>/dev/null || :
	fi
	for _ in 1 2 3 4 5; do
		remove
		left=$(docker ps --all --quiet --filter "name=$run-") || left=unknown
		[ -n "$left" ] || exit "$status"
		sleep 1
	done
	echo "with-test-servers: could not remove the containers $run-*" >&2
	exit 1
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

# Ctrl-C reaches every process of the terminal's foreground group. A
# docker client that gives up halfway may leave a container that appears
# only after the cleanup, so keep the clients out of the group where the
# system has setsid.
detach=$(command -v setsid) || detach=

# Runs a command so that a signal interrupts it: the shell handles
# signals during "wait", but not while a foreground command runs.
interruptible() {
	$detach "$@" &
	child=$!
	result=0
	wait "$child" || result=$?
	child=
	return "$result"
}

wait_for() {
	name=$1
	shift
	until docker exec "$run-$name" "$@" >/dev/null 2>&1; do
		if [ "$(date +%s)" -ge "$deadline" ]; then
			echo "with-test-servers: $name did not start:" >&2
			docker logs "$run-$name" >&2 || :
			exit 1
		fi
		sleep 0.1
	done
}

POSTGRES_PASSWORD=$(random 16)
MIKAO_TEST_DATABASE_URL=postgres://postgres@127.0.0.1:5432/postgres
MIKAO_TEST_DATABASE_PASSWORD=$POSTGRES_PASSWORD
MIKAO_TEST_REDIS_URL=redis://127.0.0.1:6379
export POSTGRES_PASSWORD MIKAO_TEST_DATABASE_URL \
	MIKAO_TEST_DATABASE_PASSWORD MIKAO_TEST_REDIS_URL

# The data is in memory and not worth keeping, so PostgreSQL need not
# wait for any disk. By default the image asks for no password on the
# loopback interface, which would hide mistakes with passwords.
interruptible docker run --detach --rm --init \
	--name "$run-postgres" --network "${TEST_NETWORK:-none}" \
	--cpus 1 --cpu-shares 256 --memory 1g \
	--tmpfs /var/lib/postgresql:size=768m \
	--env POSTGRES_PASSWORD \
	--env POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 \
	--entrypoint timeout "$POSTGRES_IMAGE" \
	"$lifetime" docker-entrypoint.sh postgres \
	-c fsync=off -c synchronous_commit=off -c full_page_writes=off \
	-c max_wal_size=128MB -c max_connections=300 >/dev/null
interruptible docker run --detach --rm --init \
	--name "$run-redis" --network "container:$run-postgres" \
	--cpus 0.5 --cpu-shares 256 --memory 128m \
	--tmpfs /data \
	--entrypoint timeout "$REDIS_IMAGE" \
	"$lifetime" redis-server --save '' --appendonly no >/dev/null

deadline=$(($(date +%s) + start_timeout))
# Over TCP: PostgreSQL first starts without it to set itself up.
wait_for postgres pg_isready --host=127.0.0.1 --username=postgres
wait_for redis redis-cli ping

# Put this run's options in the place of the "--".
separator=
for arg; do
	shift
	if [ -z "$separator" ] && [ "$arg" = -- ]; then
		separator=found
		set -- "$@" --name "$run-command" \
			--network "container:$run-postgres" \
			--env MIKAO_TEST_DATABASE_URL \
			--env MIKAO_TEST_DATABASE_PASSWORD \
			--env MIKAO_TEST_REDIS_URL
	else
		set -- "$@" "$arg"
	fi
done
interruptible "$@"
