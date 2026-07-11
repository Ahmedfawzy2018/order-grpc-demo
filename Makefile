# Order Fulfillment — Go gRPC Microservices
# Common developer tasks. Run `make help` for a summary.

# Pin generator plugin versions for reproducible codegen.
PROTOC_GEN_GO_VERSION      := v1.34.2
PROTOC_GEN_GO_GRPC_VERSION := v1.5.1

# Proto source files.
PROTO_FILES := $(shell find proto -name '*.proto' 2>/dev/null)

.PHONY: help tools proto build test vet run run-inventory run-order run-gateway clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

tools: ## Install protoc plugins needed for `make proto`
	go install google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTOC_GEN_GO_VERSION)
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@$(PROTOC_GEN_GO_GRPC_VERSION)

proto: ## Generate Go code from .proto files into gen/
	protoc \
		--go_out=gen --go_opt=paths=source_relative \
		--go-grpc_out=gen --go-grpc_opt=paths=source_relative \
		-I proto \
		$(PROTO_FILES)

build: ## Build all binaries
	go build ./...

vet: ## Run go vet
	go vet ./...

test: ## Run all tests
	go test ./...

run-inventory: ## Run inventory-service locally
	go run ./services/inventory

run-order: ## Run order-service locally
	go run ./services/order

run-gateway: ## Run api-gateway locally
	go run ./gateway

run: ## Print how to run all services (use separate terminals or docker compose)
	@echo "Run each service in its own terminal:"
	@echo "  make run-inventory   # gRPC inventory-service"
	@echo "  make run-order       # gRPC order-service"
	@echo "  make run-gateway     # REST api-gateway"
	@echo "Or run everything with: docker compose up --build"

clean: ## Remove build artifacts
	go clean ./...
