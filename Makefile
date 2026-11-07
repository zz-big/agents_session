# Use one minimum macOS version for cgo compile and link to avoid linker warnings.
MACOS_MIN ?= 11.0
export CGO_CFLAGS += -mmacosx-version-min=$(MACOS_MIN)
export CGO_LDFLAGS += -mmacosx-version-min=$(MACOS_MIN)

.PHONY: all build app cli test vet tidy clean

all: vet test build

build: app cli

app:
	go build -o bin/asx-app ./cmd/asx-app

cli:
	go build -o bin/asx ./cmd/asx

test:
	go test -race -timeout 2m ./...

vet:
	go vet ./...

tidy:
	go mod tidy

clean:
	rm -rf bin
