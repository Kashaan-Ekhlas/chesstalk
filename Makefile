SHELL := /bin/bash
.PHONY: help up down build logs migrate migrate-down sqlc sqlc-check test test-integration test-e2e lint fmt vet review probe calibrate reanalyze demo clean

GO ?= go
SQLC ?= sqlc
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
	cd api && mkdir -p bin && $(GO) build -o bin/api ./cmd/api && $(GO) build -o bin/worker ./cmd/worker && $(GO) build ./...

logs: ## Tail all compose logs
	docker compose logs -f --tail=100

migrate: ## Apply embedded migrations to DATABASE_URL
	@$(LOAD_ENV) cd api && $(GO) run ./cmd/migrate

migrate-down: ## Roll back the last embedded migration
	@$(LOAD_ENV) cd api && $(GO) run ./cmd/migrate -down

sqlc: ## Regenerate SQLC code
	cd api && $(SQLC) generate

sqlc-check: ## Fail if generated SQLC code is out of date
	cd api && $(SQLC) generate && git diff --exit-code -- internal/store/db && test -z "$$(git status --porcelain -- internal/store/db)"

test: ## Unit tests (no external services required)
	cd api && $(GO) test -race -shuffle=on ./...

test-integration: ## Integration tests against Compose postgres + redis
	docker compose up -d postgres redis
	@$(LOAD_ENV) cd api && TEST_DATABASE_URL="$${DATABASE_URL:-$(DATABASE_URL)}" TEST_REDIS_URL="$${REDIS_URL:-redis://localhost:6390/0}" $(GO) test -race -shuffle=on -p 1 -tags=integration ./...

test-e2e: ## End-to-end analyze against the fake upstream
	@$(LOAD_ENV) cd api && TEST_DATABASE_URL="$${DATABASE_URL:-$(DATABASE_URL)}" TEST_REDIS_URL="$${REDIS_URL:-redis://localhost:6390/0}" $(GO) test -race -p 1 -tags=integration ./internal/httpapi -run TestE2E

lint: ## golangci-lint + gofmt check
	cd api && $(GOLANGCI) run ./...
	@test -z "$$(gofmt -l api | grep -v '^api/internal/store/db')" || (echo "gofmt needed:"; gofmt -l api | grep -v '^api/internal/store/db'; exit 1)

fmt: ## Format Go and web sources
	cd api && gofmt -w . && goimports -w . 2>/dev/null || true
	cd web && npm run format --if-present

vet: ## go vet
	cd api && $(GO) vet ./...

review: ## CodeRabbit review of uncommitted changes
	$(CODERABBIT) review --uncommitted --include-untracked

probe: ## Live probe of one real Chess.com username
	@$(LOAD_ENV) cd api && $(GO) run ./cmd/probe -username erik

calibrate: ## Run the calibration pass (network; see reports/calibration.md)
	@$(LOAD_ENV) cd api && $(GO) run ./cmd/calibrate -out ../reports/calibration.md

reanalyze: ## Recompute analyses from stored game facts
	@$(LOAD_ENV) cd api && $(GO) run ./cmd/worker reanalyze

demo: ## Start the stack and print demo instructions
	docker compose up --build -d
	@echo "Open DEMO.md for the scripted walkthrough."

clean: ## Remove local build artefacts
	rm -rf api/bin api/coverage.out web/.next web/out
