# Use one minimum macOS version for cgo compile and link to avoid linker warnings.
MACOS_MIN ?= 11.0
export CGO_CFLAGS += -mmacosx-version-min=$(MACOS_MIN)
export CGO_LDFLAGS += -mmacosx-version-min=$(MACOS_MIN)

.PHONY: all build app cli test vet tidy clean frontend go-build go-app

# Build frontend before any Go embed consumer, including parallel make runs.
NPM ?= npm

all: frontend
	$(MAKE) vet test
	$(MAKE) go-build

frontend:
	$(NPM) --prefix frontend ci --no-audit --no-fund
	$(NPM) --prefix frontend run typecheck
	$(NPM) --prefix frontend test
	$(NPM) --prefix frontend run build

build: frontend
	$(MAKE) go-build

go-build: go-app cli

app: frontend
	$(MAKE) go-app

go-app:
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
CLAUDE_FIXTURES := internal/provider/claudecode/testdata
SEED_CLAUDE := .local/dev/home/.claude/projects/example
SEED_DAY := .local/dev/home/.codex/sessions/2026/01/01

.PHONY: dev-tool dev-seed dev-capture dev-watch dev-status dev-sessions dev-search dev-app \
	dev-real-app dev-real-capture dev-real-status dev-real-search dev-reset stack-test

dev-tool:
	go build -o bin/asx-dev ./cmd/asx-dev

# A fake agent home built from the redacted provider fixtures.
dev-seed:
	rm -rf .local/dev/home
	mkdir -p $(SEED_DAY)
	for f in recent old subagent header diverge; do cp $(FIXTURES)/$$f.jsonl $(SEED_DAY)/rollout-$$f.jsonl; done
	cp $(FIXTURES)/session_index.jsonl .local/dev/home/.codex/session_index.jsonl
	mkdir -p $(SEED_CLAUDE)/session-main/subagents
	cp $(CLAUDE_FIXTURES)/main.jsonl $(SEED_CLAUDE)/session-main.jsonl
	cp $(CLAUDE_FIXTURES)/child.jsonl $(SEED_CLAUDE)/session-main/subagents/agent-worker.jsonl
	cp $(CLAUDE_FIXTURES)/queued.jsonl $(SEED_CLAUDE)/session-queued.jsonl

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
dev-real-app: app
	$(REAL_ENV) bin/asx-app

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
	$(DEV_ENV) bin/asx-dev projects -select-all
	$(DEV_ENV) bin/asx-dev capture
	@out=$$($(DEV_ENV) bin/asx-dev status 2>/dev/null); echo "$$out"; \
	  echo "$$out" | grep -q 'with_errors=0' || { echo "stack-test: source errors"; exit 1; }; \
	  if echo "$$out" | grep -q 'sessions=0 '; then echo "stack-test: nothing captured"; exit 1; fi
	@$(DEV_ENV) bin/asx-dev search Explain 2>/dev/null | grep -q 'user_input' || { echo "stack-test: prompt search failed"; exit 1; }
	@$(DEV_ENV) bin/asx-dev search 'Final name' 2>/dev/null | grep -q 'title' || { echo "stack-test: title search failed"; exit 1; }
	@$(DEV_ENV) bin/asx-dev search 'Claude final name' 2>/dev/null | grep -q 'claudecode/session-main' || { echo "stack-test: Claude title search failed"; exit 1; }
	@$(DEV_ENV) bin/asx-dev search 'Inspect the helper' 2>/dev/null | grep -q 'claudecode/session-main/agent-worker' || { echo "stack-test: Claude child search failed"; exit 1; }
	@$(DEV_ENV) bin/asx-dev search 'First queued prompt' 2>/dev/null | grep -q 'claudecode/session-queued' || { echo "stack-test: queued prompt search failed"; exit 1; }
	@$(DEV_ENV) bin/asx-dev capture -watch >/dev/null 2>&1 & pid=$$!; sleep 1; \
	  if $(DEV_ENV) bin/asx-dev capture -timeout 5s >/dev/null 2>&1; then kill $$pid; echo "stack-test: second writer was not refused"; exit 1; fi; \
	  kill -INT $$pid; wait $$pid
	@echo "stack-test: ok"

# Aggregate format audit; never prints transcript text or native identities.
.PHONY: dev-real-claude-audit
dev-real-claude-audit:
	$(REAL_ENV) python3 scripts/claude-audit.py $(or $(MODE),inspect)

# Product CLI against the same real-data database as the other dev-real-* targets.
# Set ASX_REAL_DATA_DIR to query another project-local database. RUNNER can be /usr/bin/time -l.
ASX_REAL_DATA_DIR ?= $(CURDIR)/.local/dev/data-real
.PHONY: dev-real-asx
dev-real-asx:
	@go build -o bin/asx ./cmd/asx
	@ASX_DATA_DIR="$(ASX_REAL_DATA_DIR)" $(RUNNER) bin/asx $(ARGS)

# Aggregate Codex rollout identity audit; never prints paths, ids or text.
.PHONY: dev-real-codex-audit
dev-real-codex-audit:
	$(REAL_ENV) python3 scripts/codex-audit.py

# Project selection is explicit; discovery alone never starts capture.
.PHONY: dev-projects dev-select-projects dev-real-projects
dev-projects: dev-tool
	$(DEV_ENV) bin/asx-dev projects

dev-select-projects: dev-tool
	$(DEV_ENV) bin/asx-dev projects -select-all

dev-real-projects: dev-tool
	$(REAL_ENV) bin/asx-dev projects $(ARGS)
