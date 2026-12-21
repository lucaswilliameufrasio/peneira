SHELL := /bin/sh

ifneq (,$(shell command -v mise 2>/dev/null))
GO ?= mise exec -- go
GOLANGCI_LINT ?= mise exec -- golangci-lint
else
GO ?= go
GOLANGCI_LINT ?= golangci-lint
endif
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
BIN ?= bin/peneira

.DEFAULT_GOAL := help
.PHONY: help build install fmt fmt-check lint vet test test-race check clean

help:
	@echo "peneira — alvos:"
	@echo "  make build       compila em $(BIN)"
	@echo "  make install     go install (vai para \$$GOBIN)"
	@echo "  make check       fmt-check + vet + lint + test-race (o gate local completo)"
	@echo "  make test        testes unitários"

build:
	$(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o $(BIN) ./cmd/peneira

install:
	$(GO) install -trimpath -ldflags "-s -w -X main.version=$(VERSION)" ./cmd/peneira

fmt:
	$(GO) fmt ./...

fmt-check:
	@out="$$($(GO) fmt -n ./... | sed 's/.* -l -w //' | xargs gofmt -l 2>/dev/null)"; \
	if [ -n "$$out" ]; then echo "arquivos sem gofmt:"; echo "$$out"; exit 1; fi

vet:
	$(GO) vet ./...

lint:
	$(GOLANGCI_LINT) run ./...

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

check: fmt-check vet lint test-race

clean:
	rm -rf bin
