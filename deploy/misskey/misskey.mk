# Targets for the local Misskey instances, included by the Makefile. One
# pair serves all work trees, so what these start and stop is shared.

# Accounts and tokens of the instances. The file is outside the work
# tree so that every work tree finds the same one.
MIKAO_MISSKEY_CREDENTIALS ?= $(or $(XDG_STATE_HOME),$(HOME)/.local/state)/mikao/misskey-credentials.json

# Published on 127.0.0.1. The ports are part of the instances' addresses:
# run "make misskey-reset" before changing them.
MISSKEY_CURRENT_PORT ?= 4101
MISSKEY_OLDEST_PORT ?= 4102
export MISSKEY_CURRENT_PORT MISSKEY_OLDEST_PORT

MISSKEY_COMPOSE := docker compose --file deploy/misskey/compose.yaml
MISSKEY_NETWORK := mikao-misskey
MISSKEY_RUN = $(RUN) \
	--volume $(dir $(MIKAO_MISSKEY_CREDENTIALS)):/credentials \
	--env MIKAO_MISSKEY_CREDENTIALS=/credentials/$(notdir $(MIKAO_MISSKEY_CREDENTIALS)) \
	--env MIKAO_MISSKEY_INSTANCES="$(MIKAO_MISSKEY_INSTANCES)"

.PHONY: misskey-up misskey-down misskey-reset test-misskey test-misskey-web

# Starts both instances and makes the accounts, tokens and notes that are
# missing.
misskey-up: | $(CACHE)
	mkdir -p -m 700 $(dir $(MIKAO_MISSKEY_CREDENTIALS))
	$(MISSKEY_COMPOSE) up --detach --wait --wait-timeout 600
	$(MISSKEY_RUN) --network $(MISSKEY_NETWORK) $(GO_IMAGE) go run ./internal/misskeytest/seed \
		current=http://misskey-current.localhost:$(MISSKEY_CURRENT_PORT) \
		oldest=http://misskey-oldest.localhost:$(MISSKEY_OLDEST_PORT)

# Stops the instances and keeps their data.
misskey-down:
	$(MISSKEY_COMPOSE) down

# Removes the instances with their data and credentials.
misskey-reset:
	$(MISSKEY_COMPOSE) down --volumes
	rm -f $(MIKAO_MISSKEY_CREDENTIALS) $(MIKAO_MISSKEY_CREDENTIALS).lock

# Runs the tests that need the instances; "make misskey-up" comes first.
test-misskey: | $(CACHE)
	$(RUN) $(GO_IMAGE) go mod download
	POSTGRES_IMAGE=$(POSTGRES_IMAGE) REDIS_IMAGE=$(REDIS_IMAGE) TEST_NETWORK=$(MISSKEY_NETWORK) \
		scripts/with-test-servers.sh $(MISSKEY_RUN) -- $(GO_IMAGE) \
		go test -race -count=1 -timeout 5m -tags misskey -run '^TestMisskey' ./...

# Approves mikao on the pages of the instances, reads and writes notes, in a
# browser.
test-misskey-web: build
	$(RUN) --env CGO_ENABLED=0 $(GO_IMAGE) go build -o bin/ ./internal/dbtest/... ./internal/misskeytest/fakeserver
	POSTGRES_IMAGE=$(POSTGRES_IMAGE) REDIS_IMAGE=$(REDIS_IMAGE) TEST_NETWORK=$(MISSKEY_NETWORK) \
		scripts/with-test-servers.sh $(MISSKEY_RUN) --workdir /src/web -- $(PLAYWRIGHT_IMAGE) \
		npx playwright test misskey.spec.ts --project "with renderer"
