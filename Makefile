# Project Build Configurations
BINARY_NAME=hth
BUILD_DIR=bin
MAIN_PATH=./cmd/hth

.PHONY: all build install test clean

all: build

build:
	@echo "🔨 Compiling $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	go build -o $(BUILD_DIR)/$(BINARY_NAME) $(MAIN_PATH)
	@echo "✓ Code successfully compiled to $(BUILD_DIR)/$(BINARY_NAME)"

install:
	@echo "📥 Installing $(BINARY_NAME) to standard Go path..."
	go install $(MAIN_PATH)
	@echo "✓ Installation complete!"

test:
	@echo "🧪 Executing unit tests..."
	go test -v ./...

clean:
	@echo "🧹 Removing build artifacts..."
	rm -rf $(BUILD_DIR)
	@echo "✓ Workspace successfully cleaned!"
