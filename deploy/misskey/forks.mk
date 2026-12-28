# Targets for the local instances of forks of Misskey, included by the
# Makefile. They are apart from those of misskey.mk, so that who needs no
# fork need not run one. Here too, one set serves all work trees.

# Published on 127.0.0.1. The ports are part of the instances' addresses:
# run "make forks-reset" before changing them.
SHARKEY_PORT ?= 4103
MISSKEYIO_PORT ?= 4104
YOJOART_PORT ?= 4105
export SHARKEY_PORT MISSKEYIO_PORT YOJOART_PORT

# The forks to start, seed and test, by the names of their services. For one
# alone: "make forks-up test-forks FORKS=sharkey".
FORKS ?= sharkey misskeyio yojoart
sharkey_URL = http://sharkey.localhost:$(SHARKEY_PORT)
misskeyio_URL = http://misskeyio.localhost:$(MISSKEYIO_PORT)
yojoart_URL = http://yojoart.localhost:$(YOJOART_PORT)

FORKS_COMPOSE := docker compose --file deploy/misskey/forks.yaml
# A file of their own keeps the forks out of the tests of the pair.
FORKS_CREDENTIALS = $(dir $(MIKAO_MISSKEY_CREDENTIALS))forks-credentials.json
FORKS_MAKE = $(MAKE) MISSKEY_NETWORK=mikao-forks MIKAO_MISSKEY_CREDENTIALS=$(FORKS_CREDENTIALS) \
	MIKAO_MISSKEY_INSTANCES="$(FORKS)"

.PHONY: forks-up forks-seed forks-down forks-reset test-forks test-forks-web

# Starts the forks and makes the accounts, tokens and notes that are
# missing.
forks-up: | $(CACHE)
	mkdir -p -m 700 $(dir $(FORKS_CREDENTIALS))
	$(FORKS_COMPOSE) up --detach --wait --wait-timeout 600 $(FORKS)
	$(FORKS_MAKE) forks-seed

forks-seed:
	$(MISSKEY_RUN) --network $(MISSKEY_NETWORK) $(GO_IMAGE) go run ./internal/misskeytest/seed \
		$(foreach fork,$(FORKS),$(fork)=$($(fork)_URL))

# Stops the forks and keeps their data.
forks-down:
	$(FORKS_COMPOSE) down

# Removes the forks with their data and credentials.
forks-reset:
	$(FORKS_COMPOSE) down --volumes
	rm -f $(FORKS_CREDENTIALS) $(FORKS_CREDENTIALS).lock

# Run the tests of misskey.mk against the forks; "make forks-up" comes first.
test-forks:
	$(FORKS_MAKE) test-misskey
test-forks-web:
	$(FORKS_MAKE) test-misskey-web
