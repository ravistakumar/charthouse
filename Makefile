# Charthouse needs only the Go toolchain and git. `make help` lists the targets.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# Keep Go's caches inside the repo (ignored), so sandboxed shells can build.
export GOCACHE ?= $(CURDIR)/.cache/go-build
export GOMODCACHE ?= $(CURDIR)/.cache/mod

.DEFAULT_GOAL := help
.PHONY: help build test lint fmt tidy cross check fixture demo clean

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-10s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the static binary into ./bin/charthouse
	CGO_ENABLED=0 go build -trimpath -ldflags "-X github.com/ravistakumar/charthouse/internal/version.Version=$(VERSION)" -o bin/charthouse ./cmd/charthouse

test: ## Run every test with the race detector
	go test -race -count=1 ./...

lint: ## gofmt, go vet and a tidy go.mod
	@unformatted="$$(gofmt -l cmd internal)"; if [ -n "$$unformatted" ]; then \
		echo "These files need gofmt (run: make fmt):"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go mod tidy -diff

fmt: ## Format the code
	gofmt -w cmd internal

cross: ## Check that linux and windows builds compile, and that tests pass without cgo
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o /dev/null ./cmd/charthouse
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o /dev/null ./cmd/charthouse
	CGO_ENABLED=0 go test -count=1 ./...

check: lint test cross ## Everything CI runs; run before opening a pull request

fixture: ## Build the acme-shop sample repo into FX=DIR (default: a new temp directory)
	go run ./internal/fixture/mkfixture -out $${FX:-$$(mktemp -d)}

demo: ## Build, create the sample repo and walk through what Charthouse does (about a minute)
	@examples/demo/demo.sh $(DIR)

clean: ## Remove build output
	rm -rf bin
