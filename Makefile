SHELL := /bin/sh

POSTGRES_IMAGE ?= postgres:17-alpine
POSTGRES_CONTAINER ?= tranche-pg-test
POSTGRES_PORT ?= 5432
TEST_DATABASE_URL ?= postgres://postgres:postgres@localhost:$(POSTGRES_PORT)/tranche_test?sslmode=disable
MIGRATION_DATABASE_URL ?= postgres://postgres:postgres@localhost:$(POSTGRES_PORT)/tranche?sslmode=disable

.DEFAULT_GOAL := help

.PHONY: help setup fmt lint vet build test check migrate db-up db-down

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*## "}; /^[a-zA-Z_-]+:.*## / {printf "  %-10s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## Set local Git hooks
	git config core.hooksPath .githooks

fmt: ## Format Go code
	gofmt -w .

lint: ## Check RFC rules and Go formatting
	python3 scripts/check_rfc.py
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then printf 'These files need gofmt:\n%s\n' "$$unformatted"; exit 1; fi

vet: ## Verify modules, vet, and build
	go mod verify
	go vet ./...
	go build ./...

build: ## Build the tranche binary
	go build -o bin/tranche ./cmd/tranche

test: ## Run Go tests with PostgreSQL integration tests
	TRANCHE_TEST_DATABASE_URL="$${TRANCHE_TEST_DATABASE_URL:-$(TEST_DATABASE_URL)}" go test -race -count=1 ./...

check: lint vet test ## Run lint, vet, build, and tests

migrate: ## Apply database migrations
	TRANCHE_MIGRATION_DATABASE_URL="$${TRANCHE_MIGRATION_DATABASE_URL:-$(MIGRATION_DATABASE_URL)}" go run ./cmd/tranche migrate

db-up: ## Start local PostgreSQL 17 for tests and migrations
	@docker rm -f $(POSTGRES_CONTAINER) >/dev/null 2>&1 || true
	@docker run -d --name $(POSTGRES_CONTAINER) \
		-e POSTGRES_USER=postgres \
		-e POSTGRES_PASSWORD=postgres \
		-e POSTGRES_DB=tranche_test \
		-p $(POSTGRES_PORT):5432 \
		$(POSTGRES_IMAGE) >/dev/null
	@until docker exec $(POSTGRES_CONTAINER) pg_isready -U postgres -d tranche_test >/dev/null 2>&1; do sleep 1; done
	@docker exec $(POSTGRES_CONTAINER) createdb -U postgres tranche
	@echo "PostgreSQL is ready on localhost:$(POSTGRES_PORT)."

db-down: ## Stop local PostgreSQL 17
	@docker rm -f $(POSTGRES_CONTAINER) >/dev/null 2>&1 || true
