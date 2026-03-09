.PHONY: build run test lint clean

APP     := mcproxy
BIN_DIR := bin

build:
	go build -o $(BIN_DIR)/$(APP) ./cmd/mcproxy

run: build
	$(BIN_DIR)/$(APP) -config config.json

test:
	go test ./...

lint:
	golangci-lint run ./...

clean:
	rm -rf $(BIN_DIR)
