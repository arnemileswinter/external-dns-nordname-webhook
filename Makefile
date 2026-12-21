# Common tasks. CI runs the same commands.
GOLANGCI_LINT_VERSION ?= v2.16.0

.PHONY: all build test cover lint vuln snapshot clean

all: lint test build

build:
	CGO_ENABLED=0 go build -trimpath -o bin/external-dns-nordname-webhook ./cmd/webhook

test:
	go test -race -count=1 ./...

cover:
	go test -count=1 -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

# Local multi-arch binaries and image, nothing published.
snapshot:
	goreleaser release --snapshot --clean

clean:
	rm -rf bin dist coverage.out
