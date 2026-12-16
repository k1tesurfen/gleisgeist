# Gleisgeist developer tasks.
#
# Uses a local Go toolchain if one is installed, otherwise the official golang Docker image.

GO_IMAGE  ?= golang:1.27.4
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS   := -s -w -X main.version=$(VERSION)
GOCACHES  := $(HOME)/.cache/gleisgeist-go
COMPOSE   := docker compose -f deploy/docker-compose.yml --env-file deploy/.env

ifeq ($(shell command -v go 2>/dev/null),)
GO := docker run --rm -u $(shell id -u):$(shell id -g) \
	-v $(CURDIR):/src -w /src \
	-v $(GOCACHES):/cache -e GOCACHE=/cache/build -e GOMODCACHE=/cache/mod -e HOME=/tmp \
	-e CGO_ENABLED=0 -e GOOS -e GOARCH $(GO_IMAGE) go
else
GO := CGO_ENABLED=0 go
endif

NODE_IMAGE ?= node:24-slim

ifeq ($(shell command -v npm 2>/dev/null),)
NPM := docker run --rm -u $(shell id -u):$(shell id -g) -v $(CURDIR)/web:/web -v $(CURDIR)/internal/webui:/internal/webui \
	-w /web -e HOME=/tmp $(NODE_IMAGE) npm
else
NPM := cd web && npm
endif

.PHONY: build web web-types gg-mac test vet fmt tidy check db-up db-down migrate stations-sync clean run \
	dev-up dev-down dev-proxy

# The web UI is built into internal/webui/dist and embedded into the binary.
build: web | $(GOCACHES)
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/gleisgeist ./cmd/gleisgeist
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/gg ./cmd/gg

web:
	$(NPM) ci --no-audit --no-fund
	$(NPM) run build

# Regenerate web/src/api/schema.d.ts from api/openapi.yaml.
web-types:
	$(NPM) run types

# gg for the MacBook (Apple Silicon and Intel).
gg-mac: | $(GOCACHES)
	GOOS=darwin GOARCH=arm64 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/gg-darwin-arm64 ./cmd/gg
	GOOS=darwin GOARCH=amd64 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/gg-darwin-amd64 ./cmd/gg

test: | $(GOCACHES)
	$(GO) test ./...

vet: | $(GOCACHES)
	$(GO) vet ./...

fmt: | $(GOCACHES)
	$(GO) fmt ./...

tidy: | $(GOCACHES)
	$(GO) mod tidy

check: vet test

$(GOCACHES):
	mkdir -p $(GOCACHES)

# Local database (TimescaleDB on 127.0.0.1:$GLEISGEIST_DB_PORT, default 5433).
db-up: deploy/.env
	$(COMPOSE) up -d --wait db

db-down:
	$(COMPOSE) down

deploy/.env:
	@echo "deploy/.env missing: copy deploy/example.env to deploy/.env and set a password" && exit 1

# Run the locally built binary against the local database. Loads deploy/.env (database) and
# ~/.config/gleisgeist/db.env (DB API credentials).
RUN := set -a && . deploy/.env && . $(HOME)/.config/gleisgeist/db.env && set +a && \
	GLEISGEIST_DATABASE_URL="postgres://gleisgeist:$$POSTGRES_PASSWORD@127.0.0.1:$${GLEISGEIST_DB_PORT:-5433}/gleisgeist?sslmode=disable" \
	GLEISGEIST_LISTEN="$${GLEISGEIST_LISTEN:-127.0.0.1:8099}" \
	./bin/gleisgeist

# Run the whole backend locally. The API listens on 127.0.0.1:8099 (8080 is often taken on dev boxes).
run: build
	$(RUN) run

migrate: build
	$(RUN) migrate up

stations-sync: build
	$(RUN) stations sync

# Whole stack in Docker behind the local Traefik proxy: http://gleisgeist.dev.test
DEV_COMPOSE := $(COMPOSE) -f deploy/docker-compose.dev.yml

dev-up: deploy/.env dev-proxy
	GLEISGEIST_VERSION=$(VERSION) $(DEV_COMPOSE) up -d --build

dev-down:
	$(DEV_COMPOSE) down

dev-proxy:
	install -m 644 deploy/dev-proxy.yml $(HOME)/.config/wpsite/proxy/dynamic/gleisgeist.yml

clean:
	rm -rf bin web/node_modules
	find internal/webui/dist -mindepth 1 ! -name .keep -exec rm -rf {} +
