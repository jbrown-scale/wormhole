# Wormhole v2 Makefile

BINARY_NAME=wormhole
VERSION=2.0.0
BUILD_DIR=build
GO=go

# Build flags
LDFLAGS=-ldflags "-X main.version=$(VERSION) -s -w"

.PHONY: all build clean test linux darwin install deps

all: deps build

# Install dependencies
deps:
	$(GO) mod tidy
	$(GO) mod download

# Build for current platform
build:
	$(GO) build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/wormhole

# Build for Linux (amd64)
linux:
	GOOS=linux GOARCH=amd64 $(GO) build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-linux-amd64 ./cmd/wormhole

# Build for Linux (arm64)
linux-arm:
	GOOS=linux GOARCH=arm64 $(GO) build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-linux-arm64 ./cmd/wormhole

# Build for macOS (amd64)
darwin:
	GOOS=darwin GOARCH=amd64 $(GO) build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-amd64 ./cmd/wormhole

# Build for macOS (arm64 - Apple Silicon)
darwin-arm:
	GOOS=darwin GOARCH=arm64 $(GO) build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-arm64 ./cmd/wormhole

# Build all platforms
all-platforms: linux linux-arm darwin darwin-arm

# Run tests
test:
	$(GO) test -v ./...

# Clean build artifacts
clean:
	rm -rf $(BUILD_DIR)
	$(GO) clean

# Install locally
install: build
	cp $(BUILD_DIR)/$(BINARY_NAME) /usr/local/bin/

# Development run
run:
	$(GO) run ./cmd/wormhole $(ARGS)

# Format code
fmt:
	$(GO) fmt ./...

# Lint code (requires golangci-lint)
lint:
	golangci-lint run

# Show help
help:
	@echo "Wormhole v2 Build System"
	@echo ""
	@echo "Usage:"
	@echo "  make deps          - Install dependencies"
	@echo "  make build         - Build for current platform"
	@echo "  make linux         - Build for Linux amd64"
	@echo "  make linux-arm     - Build for Linux arm64"
	@echo "  make darwin        - Build for macOS amd64"
	@echo "  make darwin-arm    - Build for macOS arm64 (Apple Silicon)"
	@echo "  make all-platforms - Build for all platforms"
	@echo "  make test          - Run tests"
	@echo "  make clean         - Clean build artifacts"
	@echo "  make install       - Install to /usr/local/bin"
	@echo "  make run ARGS=...  - Run with arguments"
	@echo ""
	@echo "Examples:"
	@echo "  make linux                    # Build for your server"
	@echo "  make run ARGS='push file.tar --repo myrepo'"
