# Every tool runs in a pinned container image, so the host needs only
# Docker, make and git. Downloads and build results are kept in CACHE;
# work trees may share one by setting it to the same absolute path.
CACHE ?= $(CURDIR)/.cache

# The Dockerfile uses the same Go image; change both together.
GO_IMAGE := golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28
LINT_IMAGE := golangci/golangci-lint:v2.16.0@sha256:8e228091f8898f4c47250baee41ec2a45efe3a4e8d34872a3d041b05ce86ff93

# compose.yaml uses the same images; change both together.
POSTGRES_IMAGE := postgres:18.7-trixie@sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc
REDIS_IMAGE := redis:8.12.2-alpine@sha256:7c001f908c1ff6b7cb87fabf75dce17abea4de0f4a4a1e26d94a43a7c2a4ddb2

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

.PHONY: build test vet lint fmt fmt-check tidy tidy-check check-todo image ci up down

build: | $(CACHE)
	$(RUN) --env CGO_ENABLED=0 $(GO_IMAGE) go build -trimpath -ldflags '$(LDFLAGS)' -o bin/mikao ./cmd/mikao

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

check-todo:
	scripts/check-todo.py

image:
	docker build --build-arg VERSION=$(VERSION) --tag mikao:dev .

# The checks don't depend on each other: "make -j4 ci" is faster.
ci: check-todo fmt-check tidy-check vet lint test build

# Starts the development stack; the first run writes .env.
up: .env
	docker compose up --build --detach --wait

down:
	docker compose down

.env: | .env.example
	scripts/make-env.sh

$(CACHE):
	mkdir -p $(CACHE)/home
