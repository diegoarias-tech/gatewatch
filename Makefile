BINARY  := gatewatch
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse HEAD 2>/dev/null || echo none)
DATE    ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

export CGO_ENABLED := 0

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[1m%-10s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: build
build: ## Build ./gatewatch for this machine
	go build -trimpath -ldflags '$(LDFLAGS)' -o $(BINARY) ./cmd/gatewatch

.PHONY: test
test: ## Run the tests with the race detector
	CGO_ENABLED=1 go test -race -shuffle=on -coverprofile=coverage.out ./...

.PHONY: lint
lint: ## Run golangci-lint and shellcheck
	golangci-lint run
	shellcheck -s sh install.sh scripts/*.sh packaging/scripts/*.sh packaging/aur/*.sh

.PHONY: fmt
fmt: ## Format the code with gofumpt and goimports
	golangci-lint fmt

.PHONY: vuln
vuln: ## Check dependencies for known vulnerabilities
	go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

.PHONY: snapshot
snapshot: ## Build every release artifact locally, unsigned
	goreleaser release --snapshot --clean --skip=sign

.PHONY: clean
clean: ## Remove build output
	rm -rf $(BINARY) dist build coverage.out
