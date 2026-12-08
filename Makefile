COMPOSE ?= docker compose
GOOSE_VERSION := v3.30.2
GOOSE := $(CURDIR)/.tools/bin/goose

.PHONY: generate proto-deps goose-install migrate-up migrate-down migrate-status fmt build test race integration

generate: proto-deps
	bash scripts/generate.sh

proto-deps:
	bash scripts/proto-deps.sh

goose-install:
	mkdir -p .tools/bin
	GOBIN="$(CURDIR)/.tools/bin" go install github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION)

migrate-up:
	$(COMPOSE) run --rm migrate -env none -dir /migrations up

migrate-down:
	$(COMPOSE) run --rm migrate -env none -dir /migrations down

migrate-status:
	$(COMPOSE) run --rm migrate -env none -dir /migrations status

fmt:
	gofmt -w cmd internal

build:
	go build ./...

test:
	go test ./...

race:
	go test -race ./...

integration: goose-install
	go test -race -count=1 ./internal/storage/postgres ./internal/app
