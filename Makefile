.PHONY: help dev-infra stop-infra dev-api dev-meeting dev-realtime dev-web test lint build clean

# Default target
.DEFAULT_GOAL := help

help: ## Show this help message
	@echo "Kizuna Meeting Platform — Developer Commands"
	@echo ""
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

# Infrastructure
dev-infra: ## Start PostgreSQL and Redis infrastructure via Docker Compose
	docker compose up -d postgres redis

stop-infra: ## Stop Docker Compose infrastructure
	docker compose down

# Backend Services
dev-api: ## Run the API service locally on port 8080
	$(MAKE) -C services/api run

dev-meeting: ## Run the Meeting service locally on port 8081
	$(MAKE) -C services/meeting run

dev-realtime: ## Run the Realtime service locally on port 8082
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
	rm -rf services/api/bin services/meeting/bin services/realtime/bin apps/web/dist

