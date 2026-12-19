BINARY := tdx-mcp
CMD := ./cmd/tdx-mcp
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build test test-v test-race test-integration lint vet clean run generate

all: test build

# Same flags as .goreleaser.yaml and the Dockerfile.
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) $(CMD)

test:
	go test ./...

test-v:
	go test -v ./...

test-race:
	go test -race -cover ./...

# generate rebuilds the tdx_query_raw catalog from the go-tdx specs; run it
# after upgrading go-tdx.
generate:
	go generate ./internal/catalog

vet:
	go vet ./...

lint:
	golangci-lint run ./...

clean:
	rm -rf bin dist coverage.txt

run:
	go run $(CMD)

# Calls the real TDX API; needs TDX_CLIENT_ID and TDX_CLIENT_SECRET. Not run by CI on push.
test-integration:
	go test -tags integration -count=1 -p 1 ./...
