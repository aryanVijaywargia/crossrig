# Crossrig. `make help` lists the targets.

# Developer tools are Go tool dependencies with one modfile each under tools/ (tools/<name>.mod). They stay out of the
# app's go.mod, and Go builds each on first use. To bump one:
#   go get -modfile=tools/<name>.mod -tool <package>@<version>
# sqlc stamps its version into its output, so another version changes db/gen. CI pins the same golangci-lint version in
# .github/workflows/ci.yml, and contracts/package.json runs oapi-codegen from tools/oapi-codegen.mod.
GO_TOOL = go tool -modfile=$(CURDIR)/tools/$(1).mod $(1)
SQLC := CGO_ENABLED=0 $(call GO_TOOL,sqlc)
# Run directly and not by `go tool`, which would pass its own toolchain on.
GOLANGCI_LINT = $(shell go tool -n -modfile=$(CURDIR)/tools/golangci-lint.mod golangci-lint)
# One golangci-lint cache per checkout: a cache shared by several worktrees reports issues with paths from the others.
# With the Go of go.mod, because the linter can not read what a newer one compiled.
LINT_ENV := GOTOOLCHAIN=$(shell sed -n "s/^toolchain //p" go.mod) GOLANGCI_LINT_CACHE=$(CURDIR)/.cache/golangci-lint

# The version that `crossrig version` and GET /api/health name: the nearest v* tag, or the commit when there is none.
VERSION := $(or $(patsubst v%,%,$(shell git describe --tags --match 'v*' --dirty --always)),dev)
COMMIT := $(or $(shell git rev-parse HEAD),unknown)
DATE := $(or $(shell TZ=UTC git log -1 --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ),unknown)
VERSION_LDFLAGS := -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

.PHONY: all setup generate build build-web build-server build-design test test-go test-js lint lint-go lint-js \
        type-check check-generated dev-server dev-web clean help

all: generate build

setup: ## Install all dependencies
	go mod download
	pnpm install

generate: ## Generate all code: the contract, its Go and TypeScript types, and the database queries
	pnpm --filter @crossrig/contracts generate
	cp contracts/generated/go/server_gen.go internal/api/server_gen.go
	cd db && $(SQLC) generate

check-generated: generate ## Fail when generated code is not in step with its sources
	./scripts/check-clean-tree.sh "make generate"

# build-server embeds internal/web/static, so the pages come first, also with `make -j`.
build: build-web ## Build the pages, then the program that has them in it
	@$(MAKE) --no-print-directory build-server

build-web: ## Build the pages
	pnpm --filter web build
	rm -rf internal/web/static/*
	cp -r web/dist/* internal/web/static/
	touch internal/web/static/.gitkeep

build-server: ## Build the program into bin/crossrig
	@mkdir -p bin
	go build -ldflags "$(VERSION_LDFLAGS)" -o bin/crossrig ./cmd/crossrig

build-design: ## Build the pages on made-up data as one HTML file, web/design/dist/index.html
	pnpm --filter web build:design

test: test-go test-js ## Run all tests

# The race detector watches all code except SQLite itself, which modernc.org translates from C to Go. Watching that too
# takes most of the time of a run, and finds no race of ours. The CI workflow has the same flags.
RACE_FLAGS := -race -gcflags=modernc.org/sqlite/lib=-race=false -gcflags=modernc.org/libc=-race=false

test-go: ## Run the Go tests
	go test $(RACE_FLAGS) -timeout 20m ./...

test-js: ## Run the tests of the pages
	pnpm test

lint: lint-go lint-js type-check ## Run all linters

lint-go: ## Lint the Go code
	$(LINT_ENV) $(GOLANGCI_LINT) run ./...

lint-js: ## Lint the pages and the contract
	pnpm lint

type-check: ## Check the types of the pages
	pnpm type-check

dev-server: ## Run the server from the source
	go run ./cmd/crossrig serve

dev-web: ## Run the pages with hot reload on port 3000; they ask the server on port 8080
	pnpm dev:web

clean: ## Delete what the build made
	rm -rf bin/ web/dist/ web/design/dist/ internal/web/static/*
	touch internal/web/static/.gitkeep

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'
