.PHONY: all build build-mac ui-build mock test clean deploy-mac

BINARY_NAME=birdnet-mcp
GO_BIN?=/usr/local/go/bin/go
ifeq (,$(wildcard $(GO_BIN)))
	GO_BIN=go
endif

all: ui-build test build build-mac

ui-build:
	cd web && npm ci && npm run build

build:
	CGO_ENABLED=0 $(GO_BIN) build -ldflags="-s -w" -o dist/$(BINARY_NAME)-linux-amd64 ./cmd/birdnet-mcp

build-mac:
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO_BIN) build -ldflags="-s -w" -o dist/$(BINARY_NAME)-darwin-arm64 ./cmd/birdnet-mcp

mock:
	$(GO_BIN) run ./cmd/birdnet-mcp mock --port 8080

test:
	$(GO_BIN) test -v -race ./...

clean:
	rm -rf dist/

deploy-mac: build-mac
	ssh mac-mini 'mkdir -p ~/.openclaw/mcp-servers/birdnet-go-mcp/bin'
	scp dist/$(BINARY_NAME)-darwin-arm64 zach@mac-mini:~/.openclaw/mcp-servers/birdnet-go-mcp/bin/$(BINARY_NAME)
	ssh mac-mini 'chmod +x ~/.openclaw/mcp-servers/birdnet-go-mcp/bin/$(BINARY_NAME) && codesign -s - --force ~/.openclaw/mcp-servers/birdnet-go-mcp/bin/$(BINARY_NAME)'
