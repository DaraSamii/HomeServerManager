GO ?= go
BIN := bin/homeservermanager
ADDR ?= 127.0.0.1:18787
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build test run
build:
	CGO_ENABLED=1 $(GO) build -ldflags "-X main.version=$(VERSION)" -o $(BIN) ./cmd/homeservermanager
test:
	$(GO) vet ./... && $(GO) test ./...
	node --no-warnings --test web/proc_test.mjs
	./hsmctl_test.sh
run: build
	$(BIN) serve -addr $(ADDR) -pam-service password-auth -users $$(id -un)
