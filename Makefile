BINARY   := mia
BIN_DIR  := bin
CMD_PATH := ./cmd/mia

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

.PHONY: build install install-skill test test-race vet fmt clean

build:
	@mkdir -p $(BIN_DIR)
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY) $(CMD_PATH)

install:
	go install -trimpath -ldflags "$(LDFLAGS)" $(CMD_PATH)

install-skill:
	@mkdir -p $(HOME)/.agents/skills/mia
	cp SKILL.md $(HOME)/.agents/skills/mia/SKILL.md

test:
	go test ./...

test-race:
	go test -v -race ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w .

clean:
	rm -rf $(BIN_DIR) coverage.out
