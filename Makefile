BINARY  := firebreak
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
  -X github.com/keeeaaan/firebreak/internal/cli.Version=$(VERSION) \
  -X github.com/keeeaaan/firebreak/internal/cli.Commit=$(COMMIT) \
  -X github.com/keeeaaan/firebreak/internal/cli.Date=$(DATE)

.PHONY: build test vet fmt fmt-check live-test clean

build:
	@mkdir -p bin
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) .

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

fmt-check:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

live-test:
	@test -n "$(FIREBREAK_TEST_SERIAL)" || (echo "set FIREBREAK_TEST_SERIAL=<ip:5555>"; exit 2)
	FIREBREAK_TEST_SERIAL="$(FIREBREAK_TEST_SERIAL)" go test ./internal/engine -run TestLiveVerify -v

clean:
	rm -rf bin dist
