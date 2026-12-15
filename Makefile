GO ?= go
BIN := bin/homeservermanager
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build test run
build:
	$(GO) build -ldflags "-X main.version=$(VERSION)" -o $(BIN) ./cmd/homeservermanager
test:
	$(GO) vet ./... && $(GO) test ./...
	node --no-warnings --test web/proc_test.mjs
run: build
	$(BIN) serve
