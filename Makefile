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
	cd services/api && if command -v air >/dev/null 2>&1; then air -c .air.toml; else go run ./cmd/api; fi

dev-meeting: ## Run Meeting service locally on port 8081 (uses Air if installed)
	cd services/meeting && if command -v air >/dev/null 2>&1; then air -c .air.toml; else go run ./cmd/meeting; fi

dev-realtime: ## Run Realtime service locally on port 8082 (uses Air if installed)
	cd services/realtime && if command -v air >/dev/null 2>&1; then air -c .air.toml; else go run ./cmd/realtime; fi

# Frontend Application
dev-web: ## Start the Vite frontend development server
	npm --prefix apps/web run dev

# Verification
test: ## Run unit and integration tests across all Go services
	@echo "Testing API service..."
	cd services/api && go test -v -race ./...
	@echo "Testing Meeting service..."
	cd services/meeting && go test -v -race ./...
	@echo "Testing Realtime service..."
	cd services/realtime && go test -v -race ./...

test-web: ## Run frontend Node unit tests
	node --test apps/web/src/lib/api-error.test.js apps/web/src/lib/calendar.test.js apps/web/src/lib/room-code.test.js apps/web/src/features/meetings/livekit/chat-state.test.js apps/web/src/features/meetings/livekit/stage-layout.test.js apps/web/src/features/meetings/livekit/notes-sync.test.js apps/web/src/features/meetings/livekit/mic-processor.test.js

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
	cd services/api && go vet ./...
	@echo "Linting Meeting service..."
	cd services/meeting && go vet ./...
	@echo "Linting Realtime service..."
	cd services/realtime && go vet ./...

build: ## Build frontend assets and backend service binaries
	@echo "Building Frontend..."
	npm --prefix apps/web run build
	@echo "Building API service..."
	cd services/api && CGO_ENABLED=0 go build -o bin/api ./cmd/api
	@echo "Building Meeting service..."
	cd services/meeting && CGO_ENABLED=0 go build -o bin/meeting ./cmd/meeting
	@echo "Building Realtime service..."
	cd services/realtime && CGO_ENABLED=0 go build -o bin/realtime ./cmd/realtime

clean: ## Clean built binaries and temporary artifacts
	rm -rf services/api/bin services/meeting/bin services/realtime/bin apps/web/dist services/*/tmp
