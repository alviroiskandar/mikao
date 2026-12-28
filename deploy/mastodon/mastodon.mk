# Targets for the local Mastodon instances, included by the Makefile. One
# pair serves all work trees, so what these start and stop is shared.

# Password, tokens and the certificate of the instances' authority. The
# directory is outside the work tree so that every work tree finds the same
# one.
MIKAO_MASTODON_STATE ?= $(or $(XDG_STATE_HOME),$(HOME)/.local/state)/mikao/mastodon

# Published on 127.0.0.1. The ports are part of the instances' addresses:
# run "make mastodon-reset" before changing them.
MASTODON_CURRENT_PORT ?= 4121
MASTODON_OLDEST_PORT ?= 4122
export MASTODON_CURRENT_PORT MASTODON_OLDEST_PORT

MASTODON_COMPOSE := docker compose --file deploy/mastodon/compose.yaml
MASTODON_RUN = $(RUN) \
	--volume $(MIKAO_MASTODON_STATE):/mastodon \
	--env MIKAO_MASTODON_STATE=/mastodon \
	--env SSL_CERT_FILE=/mastodon/ca.crt

.PHONY: mastodon-up mastodon-down mastodon-reset mastodon-forget-limits test-mastodon test-mastodon-web

# Starts both instances and makes the accounts, tokens and posts that are
# missing.
mastodon-up: | $(CACHE)
	mkdir -p -m 700 $(MIKAO_MASTODON_STATE)
	$(MASTODON_COMPOSE) up --detach --wait --wait-timeout 600
	$(MASTODON_COMPOSE) cp proxy:/data/caddy/pki/authorities/local/root.crt $(MIKAO_MASTODON_STATE)/ca.crt
	cd $(MIKAO_MASTODON_STATE) && umask 077 && \
		{ [ -s password ] || od -An -N16 -tx1 /dev/urandom | tr -d ' \n' >password; }
	[ -e $(MIKAO_MASTODON_STATE)/credentials.json ] || for name in current oldest; do \
		$(MASTODON_COMPOSE) cp deploy/mastodon/accounts.rb $$name-web:/tmp/accounts.rb && \
		$(MASTODON_COMPOSE) exec -T $$name-web bundle exec rails runner /tmp/accounts.rb \
			<$(MIKAO_MASTODON_STATE)/password || exit 1; \
	done
	$(RUN) $(GO_IMAGE) go mod download
	$(MASTODON_RUN) --network mikao-mastodon $(GO_IMAGE) go run ./internal/mastodontest/seed \
		current=https://mastodon-current.localhost:$(MASTODON_CURRENT_PORT) \
		oldest=https://mastodon-oldest.localhost:$(MASTODON_OLDEST_PORT)

# Stops the instances and keeps their data.
mastodon-down:
	$(MASTODON_COMPOSE) down

# Removes the instances with their data and credentials.
mastodon-reset:
	$(MASTODON_COMPOSE) down --volumes
	rm -f $(addprefix $(MIKAO_MASTODON_STATE)/,ca.crt password credentials.json credentials.json.lock)

# Mastodon allows few registrations of applications and logins for each
# address, which repeated tests would use up.
mastodon-forget-limits:
	for name in current oldest; do \
		$(MASTODON_COMPOSE) exec -T $$name-redis sh -c \
			'redis-cli --scan --pattern "*rack::attack*" | xargs -r redis-cli del' >/dev/null || exit 1; \
	done

# Runs the tests that need the instances; "make mastodon-up" comes first.
test-mastodon: mastodon-forget-limits | $(CACHE)
	$(RUN) $(GO_IMAGE) go mod download
	POSTGRES_IMAGE=$(POSTGRES_IMAGE) REDIS_IMAGE=$(REDIS_IMAGE) TEST_NETWORK=mikao-mastodon \
		scripts/with-test-servers.sh $(MASTODON_RUN) -- $(GO_IMAGE) \
		go test -race -count=1 -timeout 5m -tags mastodon -run '^TestMastodon' ./internal/mastodon ./internal/service ./cmd/mikao

# Connects accounts on the pages of the instances, in a browser. It takes a
# mikao that is built for this test, as a normal one refuses Mastodon.
test-mastodon-web: build mastodon-forget-limits
	$(RUN) --env CGO_ENABLED=0 $(GO_IMAGE) go build -tags webassets,mastodon -o bin/mikao-with-mastodon ./cmd/mikao
	$(RUN) --env CGO_ENABLED=0 $(GO_IMAGE) go build -o bin/ ./internal/dbtest/... ./internal/misskeytest/fakeserver
	POSTGRES_IMAGE=$(POSTGRES_IMAGE) REDIS_IMAGE=$(REDIS_IMAGE) TEST_NETWORK=mikao-mastodon \
		scripts/with-test-servers.sh $(MASTODON_RUN) --env MIKAO_BINARY=../bin/mikao-with-mastodon --workdir /src/web -- $(PLAYWRIGHT_IMAGE) \
		npx playwright test mastodon.spec.ts --project "with renderer"
