.PHONY: help dev-infra stop-infra dev-backend stop-backend dev-api dev-meeting dev-realtime dev-web test test-web test-integration test-load test-recovery lint build clean

# Default target
.DEFAULT_GOAL := help

help: ## Show this help message
	@echo "Kizuna Meeting Platform — Developer Commands"
	@echo ""
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

# Infrastructure & Full Backend via Docker Compose
dev-backend: ## Run entire backend (postgres, redis, api, meeting, realtime, proxy) in Docker with Air live reload
	docker compose up --build

stop-backend: ## Stop all backend containers
	docker compose down

dev-infra: ## Start only PostgreSQL and Redis infrastructure in background
	docker compose up -d postgres redis

stop-infra: ## Stop Docker Compose infrastructure
	docker compose down

# Individual Backend Services (Local with Air/Go)
dev-api: ## Run API service locally on port 8080 (uses Air if installed)
	$(MAKE) -C services/api run

dev-meeting: ## Run Meeting service locally on port 8081 (uses Air if installed)
	$(MAKE) -C services/meeting run

dev-realtime: ## Run Realtime service locally on port 8082 (uses Air if installed)
	$(MAKE) -C services/realtime run

# Frontend Application
dev-web: ## Start the Vite frontend development server
	npm --prefix apps/web run dev

# Verification
test: ## Run unit and integration tests across all Go services
	@echo "Testing API service..."
	$(MAKE) -C services/api test
	@echo "Testing Meeting service..."
	$(MAKE) -C services/meeting test
	@echo "Testing Realtime service..."
	$(MAKE) -C services/realtime test

test-web: ## Run frontend Node unit tests
	node --test apps/web/src/lib/api-error.test.js apps/web/src/lib/calendar.test.js apps/web/src/features/meetings/livekit/chat-state.test.js apps/web/src/features/meetings/livekit/stage-layout.test.js

test-integration: ## Run real-infrastructure cross-service integration tests (requires docker compose up)
	cd tests/reliability && go test -tags=integration -v -count=1 -timeout=120s ./integration/...

test-load: ## Run k6 load tests at 10, 25, and 40 concurrent participants (requires docker compose up)
	bash scripts/run-load-tests.sh

test-recovery: ## Run real-infrastructure chaos & recovery tests (requires docker compose up)
	cd tests/reliability && go test -tags=recovery -v -count=1 -timeout=180s ./recovery/...

lint: ## Run linting and formatting verification across frontend and Go services
	@echo "Linting Frontend..."
	npm --prefix apps/web run lint
	@echo "Linting API service..."
	$(MAKE) -C services/api lint
	@echo "Linting Meeting service..."
	$(MAKE) -C services/meeting lint
	@echo "Linting Realtime service..."
	$(MAKE) -C services/realtime lint

build: ## Build frontend assets and backend service binaries
	@echo "Building Frontend..."
	npm --prefix apps/web run build
	@echo "Building API service..."
	$(MAKE) -C services/api build
	@echo "Building Meeting service..."
	$(MAKE) -C services/meeting build
	@echo "Building Realtime service..."
	$(MAKE) -C services/realtime build

clean: ## Clean built binaries and temporary artifacts
	rm -rf services/api/bin services/meeting/bin services/realtime/bin apps/web/dist services/*/tmp
