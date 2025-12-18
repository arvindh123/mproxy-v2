.PHONY: all build run clean test build-wasm-examples

# Build configuration
BINARY_NAME=mproxy
BUILD_DIR=bin
MAIN_PATH=cmd/mproxy/main.go

# Go build flags
GO_BUILD_FLAGS=-trimpath -ldflags="-s -w"

all: clean build build-wasm-examples

# Build main binary
build:
	@echo "Building mProxy..."
	@mkdir -p $(BUILD_DIR)
	go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) $(MAIN_PATH)
	@echo "✅ Binary built: $(BUILD_DIR)/$(BINARY_NAME)"

# Build WASM example plugins
build-wasm-examples:
	@echo "Building WASM example plugins..."
	@mkdir -p $(BUILD_DIR)/plugins/wasm
	
	# L4 filter example
	@if command -v tinygo > /dev/null; then \
		cd wasm-examples/l4-filter && \
		tinygo build -o ../../$(BUILD_DIR)/plugins/wasm/l4-filter.wasm -target=wasi main.go && \
		echo "✅ Built: l4-filter.wasm"; \
	else \
		echo "⚠️  TinyGo not found, skipping WASM examples"; \
	fi

# Run mProxy
run: build
	./$(BUILD_DIR)/$(BINARY_NAME) --config=config.yaml

# Run with example config
run-example: build
	./$(BUILD_DIR)/$(BINARY_NAME) --config=examples/config-example.yaml

# Clean build artifacts
clean:
	@echo "Cleaning..."
	rm -rf $(BUILD_DIR)
	@echo "✅ Cleaned"

# Run tests
test:
	go test -v ./...

# Run tests with coverage
test-coverage:
	go test -v -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

# Format code
fmt:
	go fmt ./...

# Lint code
lint:
	golangci-lint run

# Install dependencies
deps:
	go mod download
	go mod tidy

# Hot reload during development (requires air: go install github.com/cosmtrek/air@latest)
dev:
	air

# Build for multiple platforms
build-all:
	@echo "Building for multiple platforms..."
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=amd64 go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-linux-amd64 $(MAIN_PATH)
	GOOS=linux GOARCH=arm64 go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-linux-arm64 $(MAIN_PATH)
	GOOS=darwin GOARCH=amd64 go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-amd64 $(MAIN_PATH)
	GOOS=darwin GOARCH=arm64 go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-arm64 $(MAIN_PATH)
	@echo "✅ Built for all platforms"

# Docker build
docker-build:
	docker build -t mproxy:latest .

# Show help
help:
	@echo "mProxy Makefile Commands:"
	@echo ""
	@echo "  make build              - Build mProxy binary"
	@echo "  make build-wasm-examples- Build WASM example plugins (requires TinyGo)"
	@echo "  make run                - Build and run mProxy"
	@echo "  make clean              - Remove build artifacts"
	@echo "  make test               - Run tests"
	@echo "  make fmt                - Format code"
	@echo "  make deps               - Download dependencies"
	@echo "  make build-all          - Build for all platforms"
	@echo "  make help               - Show this help"
