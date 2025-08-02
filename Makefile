.PHONY: help build run test clean deps docker-build docker-run lint format migrate-up migrate-down

# Default target
help: ## Display this help message
	@echo "Available commands:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-15s\033[0m %s\n", $$1, $$2}'

# Variables
SERVICE_NAME={{SERVICE_NAME}}
IMAGE_NAME={{SERVICE_NAME_LOWER}}
VERSION?=latest
PORT={{PORT}}

# Go commands
build: ## Build the application
	@echo "Building $(SERVICE_NAME)..."
	@go build -o bin/$(SERVICE_NAME) cmd/$(SERVICE_NAME)/main.go

run: ## Run the application
	@echo "Running $(SERVICE_NAME)..."
	@go run cmd/$(SERVICE_NAME)/main.go

test: ## Run tests
	@echo "Running tests..."
	@go test -v -race -coverprofile=coverage.out ./...

test-coverage: test ## Run tests with coverage report
	@go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

bench: ## Run benchmarks
	@echo "Running benchmarks..."
	@go test -bench=. -benchmem ./...

deps: ## Download dependencies
	@echo "Downloading dependencies..."
	@go mod download
	@go mod tidy

clean: ## Clean build artifacts
	@echo "Cleaning..."
	@rm -rf bin/
	@rm -f coverage.out coverage.html

# Docker commands
docker-build: ## Build Docker image
	@echo "Building Docker image..."
	@docker build -t $(IMAGE_NAME):$(VERSION) .

docker-run: ## Run Docker container
	@echo "Running Docker container..."
	@docker run -p $(PORT):$(PORT) --env-file .env $(IMAGE_NAME):$(VERSION)

docker-compose-up: ## Start services with docker-compose
	@echo "Starting services with docker-compose..."
	@docker-compose up -d

docker-compose-down: ## Stop services with docker-compose
	@echo "Stopping services with docker-compose..."
	@docker-compose down

# Development tools
lint: ## Run linter
	@echo "Running linter..."
	@golangci-lint run

format: ## Format code
	@echo "Formatting code..."
	@go fmt ./...
	@goimports -w .

# Database migrations (implement according to your migration tool)
migrate-up: ## Run database migrations up
	@echo "Running database migrations up..."
	# Add your migration command here
	# Example: migrate -path ./migrations -database "postgres://..." up

migrate-down: ## Run database migrations down
	@echo "Running database migrations down..."
	# Add your migration command here
	# Example: migrate -path ./migrations -database "postgres://..." down 1

# Local development
dev: ## Start development environment
	@echo "Starting development environment..."
	@docker-compose up -d postgres redis
	@sleep 5
	@make migrate-up
	@make run

dev-stop: ## Stop development environment
	@echo "Stopping development environment..."
	@docker-compose down

# Production deployment
deploy: ## Deploy to production (customize as needed)
	@echo "Deploying $(SERVICE_NAME)..."
	@kubectl apply -f deployments/k8s/

# Health check
health: ## Check service health
	@echo "Checking service health..."
	@curl -f http://localhost:$(PORT)/health || echo "Service is not healthy"