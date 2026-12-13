# Developer commands for Linux, macOS, and Git Bash/WSL.
# On Windows PowerShell use scripts/dev.ps1 instead of `make dev`.

SHELL := bash
.DEFAULT_GOAL := help

# Load .env so the backend sees the same settings as docker compose.
ifneq (,$(wildcard .env))
include .env
export
endif

.PHONY: help env up down dev backend web lint test build licenses check

help: ## Show the available commands
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  make %-10s %s\n", $$1, $$2}'

env: ## Create .env from .env.example if it is missing
	@test -f .env || { cp .env.example .env && echo "created .env from .env.example"; }

up: env ## Start PostgreSQL, Keycloak, and MinIO, wait until ready, then migrate
	docker compose up -d --wait
	$(MAKE) migrate

migrate: env ## Apply database migrations (and create the dev app login and demo tenants)
	cd backend && go run ./cmd/migrate up
	cd backend && go run ./cmd/migrate seed-dev

down: ## Stop the services (data volumes are kept)
	docker compose down

dev: env web/node_modules ## Run backend and web together (Ctrl+C stops both)
	@cd backend && go build -o bin/api ./cmd/api
	@trap 'kill 0' EXIT; \
	  ./backend/bin/api & \
	  (cd web && npm run dev) & \
	  wait

backend: env ## Run only the backend
	cd backend && go run ./cmd/api

web: web/node_modules ## Run only the web dev server
	cd web && npm run dev

web/node_modules: web/package-lock.json
	cd web && npm ci
	@touch web/node_modules

lint: web/node_modules ## Lint backend and web
	cd backend && golangci-lint run ./...
	cd web && npm run lint

test: web/node_modules ## Test backend and web
	cd backend && go test -race ./...
	cd web && npm test

test-integration: env ## Tenant isolation tests against the compose PostgreSQL (needs `make up`)
	cd backend && go test -race -count=1 -p 1 -tags integration ./...

build: web/node_modules ## Build backend binary and web bundle
	cd backend && go build -o bin/api ./cmd/api
	cd web && npm run build

licenses: web/node_modules ## Check dependency licenses (ADR-0013)
	cd backend && go run github.com/google/go-licenses/v2@v2.0.1 check ./... \
	  --ignore github.com/ragbuaj/NoNameProject \
	  --allowed_licenses=MIT,Apache-2.0,BSD-2-Clause,BSD-3-Clause,ISC,PostgreSQL,MPL-2.0
	cd web && npm run licenses

check: lint test build licenses ## Everything CI runs
