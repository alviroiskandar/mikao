# Every tool runs in a pinned container image, so the host needs only
# Docker, make and git. Downloads and build results are kept in CACHE;
# work trees may share one by setting it to the same absolute path.
CACHE ?= $(CURDIR)/.cache

# The Dockerfile uses the same Go image; change both together.
GO_IMAGE := golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28
# The Dockerfile uses the same Node image; change both together.
NODE_IMAGE := node:26.15.1-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e
# Its version is that of @playwright/test in web/package.json.
PLAYWRIGHT_IMAGE := mcr.microsoft.com/playwright:v1.65.1-noble@sha256:1507cbfc550a63a6b7396791ca4f00df17beb56342d2447b3f106c306f525579
LINT_IMAGE := golangci/golangci-lint:v2.16.0@sha256:8e228091f8898f4c47250baee41ec2a45efe3a4e8d34872a3d041b05ce86ff93
SQLC_IMAGE := sqlc/sqlc:1.32.0@sha256:49581261b60f244c19f4f60396036fa3f488b6c859ef3a1c07015fe4f1b08ca0

# compose.yaml and deploy/production/compose.yaml use the same images;
# change all together.
POSTGRES_IMAGE := postgres:18.7-trixie@sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc
REDIS_IMAGE := redis:8.12.2-alpine@sha256:7c001f908c1ff6b7cb87fabf75dce17abea4de0f4a4a1e26d94a43a7c2a4ddb2
# Only for "make test-production".
NGINX_IMAGE := nginx:1.31.11-alpine@sha256:25a0ee122bb000ec1286aa01f6dd34c8e01fb1a2c730e723398c513093cdc2c8

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X mikao/internal/version.Version=$(VERSION)

# CPUs and memory a tool may take, so that a build leaves room for
# whatever else runs on the host.
TOOL_CPUS ?= 4
TOOL_MEMORY ?= 4g

RUN := docker run --rm --init \
	--cpus $(TOOL_CPUS) --cpu-shares 256 --memory $(TOOL_MEMORY) \
	--user $(shell id -u):$(shell id -g) \
	--volume $(CURDIR):/src --volume $(CACHE):/cache --workdir /src \
	--env HOME=/cache/home \
	--env GOCACHE=/cache/go-build \
	--env GOMODCACHE=/cache/go-mod \
	--env GOLANGCI_LINT_CACHE=/cache/golangci-lint \
	--env GOMAXPROCS=$(TOOL_CPUS) \
	--env GOTOOLCHAIN=local

RUN_WEB := $(RUN) --workdir /src/web --env npm_config_cache=/cache/npm

.PHONY: build test vet lint fmt fmt-check tidy tidy-check generate check-generated cli-reference check-todo test-production image ci up down
.PHONY: web-types web-build web-check web-lint web-fmt web-test web-samples web-e2e

# The tag webassets embeds the browser's files; web/embed.go.
build: web-build | $(CACHE)
	$(RUN) --env CGO_ENABLED=0 $(GO_IMAGE) go build -tags webassets -trimpath -ldflags '$(LDFLAGS)' -o bin/mikao ./cmd/mikao

# The tests have no internet access, so download the modules first.
test: | $(CACHE)
	$(RUN) $(GO_IMAGE) go mod download
	POSTGRES_IMAGE=$(POSTGRES_IMAGE) REDIS_IMAGE=$(REDIS_IMAGE) \
		scripts/with-test-servers.sh $(RUN) -- $(GO_IMAGE) go test -race ./...

vet: | $(CACHE)
	$(RUN) $(GO_IMAGE) go vet ./...

lint: | $(CACHE)
	$(RUN) $(LINT_IMAGE) golangci-lint run

fmt: | $(CACHE)
	$(RUN) $(LINT_IMAGE) golangci-lint fmt

fmt-check: | $(CACHE)
	$(RUN) $(LINT_IMAGE) golangci-lint fmt --diff

tidy: | $(CACHE)
	$(RUN) $(GO_IMAGE) go mod tidy

tidy-check: | $(CACHE)
	$(RUN) $(GO_IMAGE) go mod tidy -diff

# Turns the queries in internal/db/queries into Go.
generate: | $(CACHE)
	rm -f internal/db/*.sql.go
	$(RUN) $(SQLC_IMAGE) generate

# "sqlc diff" overlooks files left over from a deleted query file.
check-generated: | $(CACHE)
	$(RUN) $(SQLC_IMAGE) diff
	@for file in $(filter-out %/db.sql.go %/models.sql.go,$(wildcard internal/db/*.sql.go)); do \
		[ -e "internal/db/queries/$$(basename "$$file" .go)" ] || \
			{ echo "$$file: has no query file; run \"make generate\"" >&2; exit 1; }; \
	done

# Writes the TypeScript definitions of internal/web/pagedata, and samples of
# texts that internal/richtext has read.
web-types: | $(CACHE)
	$(RUN) $(GO_IMAGE) go test ./internal/web/pagedata ./internal/richtext -run 'TypeScriptIsCurrent|SamplesAreCurrent' -update

# Writes docs/cli/reference.md, the help of every command. "make test" fails
# if it is out of date.
cli-reference: | $(CACHE)
	$(RUN) $(GO_IMAGE) go test ./cmd/mikao -run ReferenceIsCurrent -update

# Packages may not run scripts while they are installed. npm rewrites
# the target; touch makes it newer than the lock file in any case.
NODE_MODULES := web/node_modules/.package-lock.json
$(NODE_MODULES): web/package.json web/package-lock.json | $(CACHE)
	$(RUN_WEB) $(NODE_IMAGE) npm ci --ignore-scripts --no-audit --no-fund
	touch $@

web-build: $(NODE_MODULES)
	$(RUN_WEB) $(NODE_IMAGE) npm run build

web-check: $(NODE_MODULES)
	$(RUN_WEB) $(NODE_IMAGE) npm run check

web-lint: $(NODE_MODULES)
	$(RUN_WEB) $(NODE_IMAGE) npm run lint

web-fmt: $(NODE_MODULES)
	$(RUN_WEB) $(NODE_IMAGE) npm run format

web-test: $(NODE_MODULES)
	$(RUN_WEB) $(NODE_IMAGE) npm test

# Shows samples of notes at http://127.0.0.1:SAMPLES_PORT until Ctrl-C.
# They are not part of what "build" makes.
SAMPLES_PORT ?= 4180
web-samples: $(NODE_MODULES)
	$(RUN_WEB) --publish 127.0.0.1:$(SAMPLES_PORT):4180 \
		--env SAMPLES_HOST=0.0.0.0 --env SAMPLES_PORT=4180 $(NODE_IMAGE) \
		sh -c 'npm run build-samples && exec node dist-samples/server/samples.js'

# Runs what "build" made, in a browser, inside one container.
web-e2e: build
	$(RUN) --env CGO_ENABLED=0 $(GO_IMAGE) go build -o bin/ ./internal/misskeytest/fakeserver
	$(RUN_WEB) $(NODE_IMAGE) npm run build-samples
	$(RUN) --env CGO_ENABLED=0 $(GO_IMAGE) go build -o bin/createdb ./internal/dbtest/createdb
	POSTGRES_IMAGE=$(POSTGRES_IMAGE) REDIS_IMAGE=$(REDIS_IMAGE) \
		scripts/with-test-servers.sh $(RUN_WEB) -- $(PLAYWRIGHT_IMAGE) npx playwright test

# Installs the production stack as docs/setup.md says and uses it, with
# certificates of its own authority and on ports that Docker picks. Takes
# about three minutes, more on a busy host, so it is not part of "ci".
test-production: | $(CACHE)
	$(RUN) --env CGO_ENABLED=0 $(GO_IMAGE) go build -o bin/ ./internal/misskeytest/fakeserver
	FAKESERVER=$(CURDIR)/bin/fakeserver NGINX_IMAGE=$(NGINX_IMAGE) \
		WORK=$(CACHE) GOMAXPROCS=$(TOOL_CPUS) deploy/production/test/test.py

check-todo:
	scripts/check-todo.py

image:
	docker build --build-arg VERSION=$(VERSION) --tag mikao:dev .
	docker build --target renderer --tag mikao-renderer:dev .

# The checks don't depend on each other: "make -j4 ci" is faster.
ci: check-todo fmt-check tidy-check check-generated vet lint test build web-check web-lint web-test web-build web-e2e

# Starts the development stack; the first run writes .env.
up: .env
	docker compose up --build --detach --wait

down:
	docker compose down

.env: | .env.example
	scripts/make-env.sh

$(CACHE):
	mkdir -p $(CACHE)/home

include deploy/misskey/misskey.mk
include deploy/misskey/forks.mk
include deploy/mastodon/mastodon.mk
