SHELL := /bin/sh

POSTGRES_IMAGE ?= postgres:17-alpine
POSTGRES_CONTAINER ?= tranche-pg-test
POSTGRES_PORT ?= 5432
TEST_DATABASE_URL ?= postgres://postgres:postgres@localhost:$(POSTGRES_PORT)/tranche_test?sslmode=disable
MIGRATION_DATABASE_URL ?= postgres://postgres:postgres@localhost:$(POSTGRES_PORT)/tranche?sslmode=disable
BIN_DIR ?= bin
WEB_DIR ?= frontend
BUF_VERSION ?= 1.76.0
PROTOC_GEN_GO_VERSION ?= 1.36.12
PROTOC_GEN_GO_GRPC_VERSION ?= 1.6.2
PROTOC_GEN_GRPC_GATEWAY_VERSION ?= 2.35.0
PROTOC_GEN_OPENAPIV2_VERSION ?= 2.35.0
BUF_DOWNLOAD_URL ?= https://github.com/bufbuild/buf/releases/download/v$(BUF_VERSION)/buf-$(shell uname -s)-$(shell uname -m)
PROTO_TOOLS_STAMP := $(BIN_DIR)/.proto-tools-$(BUF_VERSION)-$(PROTOC_GEN_GO_VERSION)-$(PROTOC_GEN_GO_GRPC_VERSION)-$(PROTOC_GEN_GRPC_GATEWAY_VERSION)-$(PROTOC_GEN_OPENAPIV2_VERSION)

.DEFAULT_GOAL := help

.PHONY: help setup fmt lint proto-tools proto-lint proto-generate proto-check web-deps web-format web-analyze web-test web-build web-check web-run vet build test check migrate db-up db-down simulate restore-drill verify-ledger verify-snapshots

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*## "}; /^[a-zA-Z_-]+:.*## / {printf "  %-10s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## Set local Git hooks
	git config core.hooksPath .githooks

fmt: ## Format Go code
	gofmt -w .

lint: ## Check RFC rules and Go formatting
	python3 scripts/check_rfc.py
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then printf 'These files need gofmt:\n%s\n' "$$unformatted"; exit 1; fi

proto-tools: $(PROTO_TOOLS_STAMP) ## Install pinned Buf and protoc plugins into bin/

$(PROTO_TOOLS_STAMP):
	@mkdir -p $(BIN_DIR)
	curl -fsSL "$(BUF_DOWNLOAD_URL)" -o $(BIN_DIR)/buf
	chmod +x $(BIN_DIR)/buf
	GOBIN=$(CURDIR)/$(BIN_DIR) go install google.golang.org/protobuf/cmd/protoc-gen-go@v$(PROTOC_GEN_GO_VERSION)
	GOBIN=$(CURDIR)/$(BIN_DIR) go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v$(PROTOC_GEN_GO_GRPC_VERSION)
	GOBIN=$(CURDIR)/$(BIN_DIR) go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-grpc-gateway@v$(PROTOC_GEN_GRPC_GATEWAY_VERSION)
	GOBIN=$(CURDIR)/$(BIN_DIR) go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-openapiv2@v$(PROTOC_GEN_OPENAPIV2_VERSION)
	@touch $@

proto-lint: ## Lint protobuf contracts
	PATH="$(CURDIR)/$(BIN_DIR):$$(go env GOPATH)/bin:$$PATH" buf lint

proto-generate: ## Generate Go gRPC, Gateway, and OpenAPI files from protos
	PATH="$(CURDIR)/$(BIN_DIR):$$(go env GOPATH)/bin:$$PATH" buf generate

proto-check: ## Verify generated proto code and OpenAPI are up to date
	$(MAKE) proto-generate
	@if [ -n "$$(git status --porcelain -- gen/go gen/openapi)" ]; then git status --short -- gen/go gen/openapi; echo "Generated proto outputs are out of date. Run make proto-generate." >&2; exit 1; fi

web-deps: ## Install Flutter web client dependencies
	cd $(WEB_DIR) && flutter pub get

web-format: ## Format Flutter web client code
	cd $(WEB_DIR) && dart format lib test

web-analyze: ## Analyze the Flutter web client
	cd $(WEB_DIR) && flutter analyze

web-test: ## Run Flutter web client tests
	cd $(WEB_DIR) && flutter test

web-build: ## Build the Flutter web client in release mode
	cd $(WEB_DIR) && flutter build web --release

web-check: ## Check format, analyze, test, and build the Flutter web client
	cd $(WEB_DIR) && dart format --output=none --set-exit-if-changed lib test
	cd $(WEB_DIR) && flutter analyze
	cd $(WEB_DIR) && flutter test
	cd $(WEB_DIR) && flutter build web --release

web-run: ## Run the Flutter web client in Chrome on port 3000
	cd $(WEB_DIR) && flutter run -d chrome --web-port=3000 --dart-define=API_BASE_URL="$${API_BASE_URL:-http://localhost:8080}"

vet: ## Verify modules, vet, and build
	go mod verify
	go vet ./...
	go build ./...

build: ## Build the tranche binary
	go build -o bin/tranche ./cmd/tranche

test: ## Run Go tests with PostgreSQL integration tests
	TRANCHE_TEST_DATABASE_URL="$${TRANCHE_TEST_DATABASE_URL:-$(TEST_DATABASE_URL)}" go test -race -count=1 ./...

check: lint proto-lint vet test ## Run lint, proto lint, vet, build, and tests

migrate: ## Apply database migrations
	TRANCHE_MIGRATION_DATABASE_URL="$${TRANCHE_MIGRATION_DATABASE_URL:-$(MIGRATION_DATABASE_URL)}" go run ./cmd/tranche migrate

simulate: ## Run deterministic simulator (set TRANCHE_DEMO_MODE=true and TRANCHE_SIM_DATABASE_URL)
	go run ./cmd/tranche simulate -scenario "$${SIM_SCENARIO:-baseline}" -seed "$${SIM_SEED:-1}" -periods "$${SIM_PERIODS:-6}"

verify-ledger: ## Reconcile the configured ledger database with zero tolerance
	go run ./cmd/tranche verify-ledger

verify-snapshots: ## Verify stored signed policy snapshots
	go run ./cmd/tranche verify-snapshots

restore-drill: ## Run the PostgreSQL PITR restore drill in temporary Docker containers
	./scripts/restore-drill.sh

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
