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
	-e CGO_ENABLED=0 $(GO_IMAGE) go
else
GO := CGO_ENABLED=0 go
endif

.PHONY: build test vet fmt tidy check db-up db-down migrate stations-sync clean

build: | $(GOCACHES)
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/gleisgeist ./cmd/gleisgeist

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
	./bin/gleisgeist

migrate: build
	$(RUN) migrate up

stations-sync: build
	$(RUN) stations sync

clean:
	rm -rf bin
