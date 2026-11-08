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
	go build -o bin/asx-dev ./cmd/asx-dev

test:
	go test -race -timeout 2m ./...

vet:
	go vet ./...

tidy:
	go mod tidy

clean:
	rm -rf bin

# ---------------------------------------------------------------------------
# Local dev stack. Everything it generates stays in .local/dev (ignored via
# .git/info/exclude) and bin/. Nothing is written outside the project; only
# the dev-real-* targets read real agent data, and they only read it.
# Removals use literal project-relative paths, never variables.
DEV_ENV  := ASX_AGENT_HOME=$(CURDIR)/.local/dev/home ASX_DATA_DIR=$(CURDIR)/.local/dev/data
REAL_ENV := ASX_DATA_DIR=$(CURDIR)/.local/dev/data-real
FIXTURES := internal/provider/codex/testdata
SEED_DAY := .local/dev/home/.codex/sessions/2026/01/01

.PHONY: dev-tool dev-seed dev-capture dev-watch dev-status dev-sessions dev-search dev-app \
	dev-real-capture dev-real-status dev-real-search dev-reset stack-test

dev-tool:
	go build -o bin/asx-dev ./cmd/asx-dev

# A fake agent home built from the redacted provider fixtures.
dev-seed:
	rm -rf .local/dev/home
	mkdir -p $(SEED_DAY)
	for f in recent old subagent header diverge; do cp $(FIXTURES)/$$f.jsonl $(SEED_DAY)/rollout-$$f.jsonl; done
	cp $(FIXTURES)/session_index.jsonl .local/dev/home/.codex/session_index.jsonl

dev-capture: dev-tool
	$(DEV_ENV) bin/asx-dev capture

dev-watch: dev-tool
	$(DEV_ENV) bin/asx-dev capture -watch

dev-status: dev-tool
	$(DEV_ENV) bin/asx-dev status

dev-sessions: dev-tool
	$(DEV_ENV) bin/asx-dev sessions

# make dev-search Q="some words" [FIELDS=user_input,tool]
dev-search: dev-tool
	$(DEV_ENV) bin/asx-dev search $(if $(FIELDS),-fields $(FIELDS)) $(Q)

dev-app: app
	$(DEV_ENV) bin/asx-app

# Real agent data, read only, into a separate project-local database.
dev-real-capture: dev-tool
	$(REAL_ENV) bin/asx-dev capture

dev-real-status: dev-tool
	$(REAL_ENV) bin/asx-dev status

dev-real-search: dev-tool
	$(REAL_ENV) bin/asx-dev search $(if $(FIELDS),-fields $(FIELDS)) $(Q)

dev-reset:
	rm -rf .local/dev/home .local/dev/data .local/dev/data-real

# End-to-end on the fake home: seed, capture with the real components, query,
# and check that a second writer on the same data directory is refused.
stack-test: dev-seed dev-tool
	rm -rf .local/dev/data
	$(DEV_ENV) bin/asx-dev capture
	@out=$$($(DEV_ENV) bin/asx-dev status 2>/dev/null); echo "$$out"; \
	  echo "$$out" | grep -q 'with_errors=0' || { echo "stack-test: source errors"; exit 1; }; \
	  if echo "$$out" | grep -q 'sessions=0 '; then echo "stack-test: nothing captured"; exit 1; fi
	@$(DEV_ENV) bin/asx-dev search Explain 2>/dev/null | grep -q 'user_input' || { echo "stack-test: prompt search failed"; exit 1; }
	@$(DEV_ENV) bin/asx-dev search 'Final name' 2>/dev/null | grep -q 'title' || { echo "stack-test: title search failed"; exit 1; }
	@$(DEV_ENV) bin/asx-dev capture -watch >/dev/null 2>&1 & pid=$$!; sleep 1; \
	  if $(DEV_ENV) bin/asx-dev capture -timeout 5s >/dev/null 2>&1; then kill $$pid; echo "stack-test: second writer was not refused"; exit 1; fi; \
	  kill -INT $$pid; wait $$pid
	@echo "stack-test: ok"
