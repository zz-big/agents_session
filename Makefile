# Use one minimum macOS version for cgo compile and link to avoid linker warnings.
MACOS_MIN ?= 11.0
export CGO_CFLAGS += -mmacosx-version-min=$(MACOS_MIN)
export CGO_LDFLAGS += -mmacosx-version-min=$(MACOS_MIN)

.PHONY: all build app cli test vet tidy clean frontend frontend-dist go-build go-app

# Build frontend before any Go embed consumer, including parallel make runs.
NPM ?= npm
FRONTEND_DEPS := frontend/node_modules/.package-lock.json

all: frontend
	$(MAKE) vet test
	$(MAKE) go-build

# Reinstall from the lockfile only when it changes.
$(FRONTEND_DEPS): frontend/package.json frontend/package-lock.json
	$(NPM) --prefix frontend ci --no-audit --no-fund
	touch $@

frontend: $(FRONTEND_DEPS)
	$(NPM) --prefix frontend run typecheck
	$(NPM) --prefix frontend test
	$(NPM) --prefix frontend run build

frontend-dist: $(FRONTEND_DEPS)
	$(NPM) --prefix frontend run build

build: frontend-dist
	$(MAKE) go-build

go-build: go-app cli

app: frontend-dist
	$(MAKE) go-app

go-app:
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
	rm -rf bin frontend/dist frontend/build

# Production: real agent home, data in ~/.asx (the config defaults).
.PHONY: run
run: build
	bin/asx-app

# ---------------------------------------------------------------------------
# Dev: the same real agent home as production, read only, but the database and
# project selection live in ~/.asx-dev instead of ~/.asx.
ifeq ($(strip $(HOME)),)
$(error HOME is not set)
endif
DEV_ENV := ASX_DATA_DIR=$(HOME)/.asx-dev

# Install the CLI into ~/.local/bin and the asx skill where agents find it:
# ~/.agents/skills (Codex and others) plus a link from ~/.claude/skills. The
# only writes to agent directories; they touch nothing but the asx skill.
SKILL_HOME := $(HOME)/.agents/skills/asx
CLAUDE_SKILL := $(HOME)/.claude/skills/asx
.PHONY: install uninstall
install: cli
	install -d $(HOME)/.local/bin $(SKILL_HOME) $(HOME)/.claude/skills
	install -m 0755 bin/asx $(HOME)/.local/bin/asx
	install -m 0644 skills/asx/SKILL.md $(SKILL_HOME)/SKILL.md
	@if [ -e $(CLAUDE_SKILL) ] && [ ! -L $(CLAUDE_SKILL) ]; then echo "$(CLAUDE_SKILL) exists and is not a link; move it away first"; exit 1; fi
	ln -sfn $(SKILL_HOME) $(CLAUDE_SKILL)

uninstall:
	rm -f $(HOME)/.local/bin/asx $(CLAUDE_SKILL) $(SKILL_HOME)/SKILL.md
	-rmdir $(SKILL_HOME)

.PHONY: dev dev-shell dev-asx dev-claude-audit dev-codex-audit dev-opencode-audit stack-test

dev: build
	$(DEV_ENV) bin/asx-app

# A subshell where asx is bin/asx on the dev database; exit returns.
dev-shell: cli
	@echo "asx dev shell: asx uses $(HOME)/.asx-dev; type exit to leave"
	@$(DEV_ENV) PATH="$(CURDIR)/bin:$$PATH" $${SHELL:-/bin/sh}

# make dev-asx ARGS="list --json" [RUNNER="/usr/bin/time -l"]; the timer covers only the CLI.
dev-asx:
	@go build -o bin/asx ./cmd/asx
	@$(DEV_ENV) $(RUNNER) bin/asx $(ARGS)

# Aggregate format audit; never prints transcript text or native identities.
dev-claude-audit:
	$(DEV_ENV) python3 scripts/claude-audit.py $(or $(MODE),inspect)

# Record-kind census over every discovered source, from each provider's catalog;
# prints counts per kind only and never opens a database.
dev-census:
	@$(DEV_ENV) go run ./cmd/asx-census

# Aggregate Codex rollout identity audit; never prints paths, ids or text.
dev-codex-audit:
	$(DEV_ENV) python3 scripts/codex-audit.py

# OpenCode schema audit on a copy of its database; prints schema facts and counts only.
dev-opencode-audit:
	$(DEV_ENV) python3 scripts/opencode-audit.py

# End-to-end on a fake agent home built from the redacted provider fixtures, in a
# temporary directory the script removes on exit; see docs/dev.md.
stack-test: cli
	scripts/stack-test.sh
