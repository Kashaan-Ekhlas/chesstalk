SHELL := /bin/bash
.PHONY: help up down build logs migrate migrate-down sqlc sqlc-check test test-integration test-e2e lint fmt vet review probe calibrate reanalyze demo clean

GO ?= go
SQLC ?= sqlc
GOOSE ?= goose
GOLANGCI ?= golangci-lint
CODERABBIT ?= coderabbit
DATABASE_URL ?= postgres://chesstalk:chesstalk@localhost:5544/chesstalk?sslmode=disable

# Recipes that touch live services load .env when it exists, so `make probe`
# and friends work without the caller exporting variables first.
LOAD_ENV = set -a; if [ -f .env ]; then . ./.env; fi; set +a;

help:
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

up: ## Start postgres, redis, api, worker and web
	docker compose up --build -d
	@echo "web http://localhost:3080  api http://localhost:8088"

down: ## Stop the stack (keeps the database volume)
	docker compose down

build: ## Build api and worker binaries locally
	cd backend && mkdir -p bin && $(GO) build -o bin/api ./cmd/api && $(GO) build -o bin/worker ./cmd/worker && $(GO) build ./...

logs: ## Tail all compose logs
	docker compose logs -f --tail=100

migrate: ## Apply goose migrations to DATABASE_URL
	@$(LOAD_ENV) cd backend && $(GOOSE) -dir sql/migrations postgres "$$DATABASE_URL" up

migrate-down: ## Roll back the last goose migration
	@$(LOAD_ENV) cd backend && $(GOOSE) -dir sql/migrations postgres "$$DATABASE_URL" down

sqlc: ## Regenerate SQLC code
	cd backend && $(SQLC) generate

sqlc-check: ## Fail if generated SQLC code is out of date
	cd backend && $(SQLC) generate && git diff --exit-code -- internal/store/db && test -z "$$(git status --porcelain -- internal/store/db)"

test: ## Unit tests (no external services required)
	cd backend && $(GO) test -race -shuffle=on ./...

test-integration: ## Integration tests against Compose postgres + redis
	docker compose up -d postgres redis
	@$(LOAD_ENV) cd backend && TEST_DATABASE_URL="$${DATABASE_URL:-$(DATABASE_URL)}" TEST_REDIS_URL="$${REDIS_URL:-redis://localhost:6390/0}" $(GO) test -race -shuffle=on -p 1 -tags=integration ./...

test-e2e: ## End-to-end analyze against the fake upstream
	@$(LOAD_ENV) cd backend && TEST_DATABASE_URL="$${DATABASE_URL:-$(DATABASE_URL)}" TEST_REDIS_URL="$${REDIS_URL:-redis://localhost:6390/0}" $(GO) test -race -p 1 -tags=integration ./internal/httpapi -run TestE2E

lint: ## golangci-lint + gofmt check
	cd backend && $(GOLANGCI) run ./...
	@test -z "$$(gofmt -l backend | grep -v '^backend/internal/store/db')" || (echo "gofmt needed:"; gofmt -l backend | grep -v '^backend/internal/store/db'; exit 1)

fmt: ## Format Go and web sources
	cd backend && gofmt -w . && goimports -w . 2>/dev/null || true
	cd web && npm run format --if-present

vet: ## go vet
	cd backend && $(GO) vet ./...

review: ## CodeRabbit review of uncommitted changes
	$(CODERABBIT) review --uncommitted --include-untracked

probe: ## Live probe of one real Chess.com username
	@$(LOAD_ENV) cd backend && $(GO) run ./cmd/probe -username erik

calibrate: ## Run the calibration pass (network; see reports/calibration.md)
	@$(LOAD_ENV) cd backend && $(GO) run ./cmd/calibrate -out ../reports/calibration.md

reanalyze: ## Recompute analyses from stored game facts
	@$(LOAD_ENV) cd backend && $(GO) run ./cmd/worker reanalyze

demo: ## Start the stack and print demo instructions
	docker compose up --build -d
	@echo "Open DEMO.md for the scripted walkthrough."

clean: ## Remove local build artefacts
	rm -rf backend/bin backend/coverage.out web/.next web/out
