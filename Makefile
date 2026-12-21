# Use one minimum macOS version for cgo compile and link to avoid linker warnings.
MACOS_MIN ?= 12.0
HOST_OS := $(shell go env GOHOSTOS)
ifeq ($(HOST_OS),windows)
EXE := .exe
BUILD_GO := CGO_ENABLED=0 go
TEST_GO := CGO_ENABLED=1 go
ifeq ($(origin CC),default)
export CC := $(shell if command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1; then echo x86_64-w64-mingw32-gcc; else echo gcc; fi)
endif
else ifeq ($(HOST_OS),linux)
BUILD_GO := CGO_ENABLED=0 go
TEST_GO := go
else
BUILD_GO := go
TEST_GO := go
endif
ifeq ($(HOST_OS),darwin)
export CGO_CFLAGS += -mmacosx-version-min=$(MACOS_MIN)
export CGO_LDFLAGS += -mmacosx-version-min=$(MACOS_MIN)
endif

# CHANNEL names the build: empty is the installed product (asx, ~/.asx), dev is
# asx-dev with ~/.asx-dev. The binary carries it, so its data folder, command,
# skill, window and Tailscale names follow; see internal/config.
CHANNEL ?=
# VERSION is shown by asx --version and the app's About section, and names the packages.
VERSION ?= 0.1.3
VERSION_FLAG = -X asx/internal/config.version=$(VERSION)
NAME := asx$(if $(CHANNEL),-$(CHANNEL))
BIN := bin$(if $(CHANNEL),/$(CHANNEL))
CHANNEL_FLAG = -ldflags "-X asx/internal/config.channel=$(CHANNEL) $(VERSION_FLAG)"
APP_CHANNEL_FLAG = -ldflags "-X asx/internal/config.channel=$(CHANNEL) $(VERSION_FLAG)$(if $(EXE), -H windowsgui)"
ifneq ($(CHANNEL),)
ifneq ($(filter install uninstall app dmg install-app uninstall-app,$(MAKECMDGOALS)),)
$(error $(MAKECMDGOALS) is for asx only; install the $(NAME) skill from the settings of its app)
endif
endif

.PHONY: all build cli test vet clean frontend frontend-dist go-build go-app

# Build frontend before any Go embed consumer, including parallel make runs.
ifeq ($(HOST_OS),windows)
NPM ?= MSYS2_ARG_CONV_EXCL='*' cmd.exe /c npm.cmd
else
NPM ?= npm
endif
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

# Linux ships the CLI only; cmd/asx-app builds on macOS and Windows.
go-build: $(if $(filter linux,$(HOST_OS)),cli,go-app cli)

go-app:
	$(BUILD_GO) build -trimpath $(APP_CHANNEL_FLAG) -o $(BIN)/$(NAME)-app$(EXE) ./cmd/asx-app

cli:
	$(BUILD_GO) build -trimpath $(CHANNEL_FLAG) -o $(BIN)/$(NAME)$(EXE) ./cmd/asx

test:
	$(TEST_GO) test -race -timeout 2m ./...

vet:
	$(BUILD_GO) vet ./...

clean:
	rm -rf bin frontend/dist frontend/build

# The app of the chosen channel on the real agent home.
.PHONY: run
run: build
	$(BIN)/$(NAME)-app$(EXE)

# ---------------------------------------------------------------------------
# Dev: the same real agent home as production, read only, built with CHANNEL=dev
# so that nothing it stores or installs is shared with asx.
ifneq ($(HOST_OS),windows)
ifeq ($(strip $(HOME)),)
$(error HOME is not set)
endif
endif

# Install the CLI into ~/.local/bin and the asx skill where agents find it:
# ~/.agents/skills (Codex and others) plus a link from ~/.claude/skills. The
# only writes to agent directories; they touch nothing but the asx skill.
SKILL_HOME := $(HOME)/.agents/skills/asx
CLAUDE_SKILL := $(HOME)/.claude/skills/asx
.PHONY: install uninstall
ifeq ($(HOST_OS),windows)
install uninstall:
	@echo "Use the Windows desktop app to manage the command and skills."; exit 1
else
install: cli
	install -d $(HOME)/.local/bin $(SKILL_HOME) $(HOME)/.claude/skills
	install -m 0755 bin/asx $(HOME)/.local/bin/asx
	install -m 0644 skills/asx/SKILL.md $(SKILL_HOME)/SKILL.md
	@if [ "$$(readlink $(CLAUDE_SKILL))" = "$(SKILL_HOME)" ]; then :; \
	elif [ -e $(CLAUDE_SKILL) ] || [ -L $(CLAUDE_SKILL) ]; then echo "$(CLAUDE_SKILL) is not a link asx made; move it away first"; exit 1; \
	else ln -s $(SKILL_HOME) $(CLAUDE_SKILL); fi

uninstall:
	rm -f $(HOME)/.local/bin/asx $(SKILL_HOME)/SKILL.md
	@if [ "$$(readlink $(CLAUDE_SKILL))" = "$(SKILL_HOME)" ]; then rm $(CLAUDE_SKILL); fi
	-rmdir $(SKILL_HOME)
endif

# A local asx.app: arm64 and x86_64 merged, the CLI next to the app binary so
# the app can link it, ad-hoc signed. Not notarized: macOS asks before a
# downloaded copy opens for the first time.
BUNDLE_ID ?= local.asx.desktop
APP := bin/app.noindex/asx.app
INSTALLED_APP := $(HOME)/Applications/asx.app
ARCHS := arm64 amd64
APP_RUNNING = pgrep -qf '$(INSTALLED_APP)/Contents/MacOS/asx-app'
.PHONY: app dmg install-app uninstall-app icon
ifeq ($(HOST_OS),windows)
app: build
	mkdir -p bin/windows-package bin/release
	sh scripts/licenses.sh > bin/windows-package/Licenses.txt
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/package-windows.ps1 -Version $(VERSION) -Arch $(shell go env GOARCH)

icon:
	python scripts/icon-windows.py

dmg install-app uninstall-app:
	@echo "This target is available on macOS only."; exit 1
else ifeq ($(HOST_OS),linux)
LINUX_PACKAGE := asx-$(VERSION)-linux-$(shell go env GOARCH)
.PHONY: cli-package
cli-package: cli
	rm -rf bin/linux-package bin/release/$(LINUX_PACKAGE).tar.gz bin/release/$(LINUX_PACKAGE).tar.gz.sha256
	install -d bin/linux-package/$(LINUX_PACKAGE) bin/release
	cp bin/asx skills/asx/SKILL.md LICENSE THIRD_PARTY_NOTICES.md bin/linux-package/$(LINUX_PACKAGE)/
	sh scripts/licenses.sh > bin/linux-package/$(LINUX_PACKAGE)/Licenses.txt
	tar -C bin/linux-package -czf bin/release/$(LINUX_PACKAGE).tar.gz $(LINUX_PACKAGE)
	rm -rf bin/linux-package
	cd bin/release && sha256sum $(LINUX_PACKAGE).tar.gz > $(LINUX_PACKAGE).tar.gz.sha256

app icon dmg install-app uninstall-app:
	@echo "Linux ships the asx CLI only: make install, or make cli-package for a release archive."; exit 1
else
app: frontend-dist
	rm -rf bin/app.noindex bin/arch
	for arch in $(ARCHS); do \
		GOARCH=$$arch CGO_ENABLED=1 go build -trimpath -ldflags "$(VERSION_FLAG)" -o bin/arch/$$arch/asx-app ./cmd/asx-app || exit 1; \
		GOARCH=$$arch go build -trimpath -ldflags "$(VERSION_FLAG)" -o bin/arch/$$arch/asx ./cmd/asx || exit 1; \
	done
	install -d $(APP)/Contents/MacOS $(APP)/Contents/Resources
	cp scripts/asx.icns $(APP)/Contents/Resources/asx.icns
	sh scripts/licenses.sh > $(APP)/Contents/Resources/Licenses.txt
	lipo -create -output $(APP)/Contents/MacOS/asx-app $(foreach a,$(ARCHS),bin/arch/$(a)/asx-app)
	lipo -create -output $(APP)/Contents/MacOS/asx $(foreach a,$(ARCHS),bin/arch/$(a)/asx)
	sed -e 's/@BUNDLE_ID@/$(BUNDLE_ID)/' -e 's/@VERSION@/$(VERSION)/' -e "s/@BUILD@/$$(git rev-list --count HEAD)/" \
		-e 's/@MACOS_MIN@/$(MACOS_MIN)/' scripts/Info.plist > $(APP)/Contents/Info.plist
	codesign --force --sign - $(APP)/Contents/MacOS/asx
	codesign --force --sign - --identifier $(BUNDLE_ID) $(APP)
	rm -rf bin/arch

# The download: a disk image with a link to Applications, and its checksum.
DMG := asx-$(VERSION).dmg
dmg: app
	rm -rf bin/dmg.noindex bin/release
	install -d bin/dmg.noindex bin/release
	ditto $(APP) bin/dmg.noindex/asx.app
	ln -s /Applications bin/dmg.noindex/Applications
	hdiutil create -volname asx -srcfolder bin/dmg.noindex -fs HFS+ -format ULMO bin/release/$(DMG)
	rm -rf bin/dmg.noindex
	cd bin/release && shasum -a 256 $(DMG) > $(DMG).sha256

icon:
	rm -rf bin/asx.iconset
	swift scripts/icon.swift scripts/icon-mask.png bin/asx.iconset cmd/asx-app/tray.png
	iconutil -c icns bin/asx.iconset -o scripts/asx.icns
	rm -rf bin/asx.iconset

install-app: app
	@if $(APP_RUNNING); then echo "asx is running; quit it from the menu bar first"; exit 1; fi
	install -d $(HOME)/Applications
	rm -rf $(INSTALLED_APP)
	ditto $(APP) $(INSTALLED_APP)
	@echo "installed $(INSTALLED_APP)"

uninstall-app:
	@if $(APP_RUNNING); then echo "asx is running; quit it from the menu bar first"; exit 1; fi
	rm -rf $(INSTALLED_APP)
	@if [ "$$(readlink $(HOME)/.local/bin/asx)" = "$(INSTALLED_APP)/Contents/MacOS/asx" ]; then rm $(HOME)/.local/bin/asx; fi
endif

.PHONY: dev dev-cli dev-shell dev-asx dev-census dev-check dev-audit dev-claude-audit dev-opencode-audit stack-test

dev:
	$(MAKE) CHANNEL=dev run

# bin/dev holds only dev binaries, so on PATH asx stays the installed one.
dev-cli:
	@$(MAKE) --no-print-directory CHANNEL=dev cli

# A subshell with asx-dev on PATH; exit returns.
dev-shell: dev-cli
	@echo "asx-dev uses $(HOME)/.asx-dev, asx stays the installed one; type exit to leave"
	@PATH="$(CURDIR)/bin/dev:$$PATH" "$${SHELL:-/bin/sh}"

# make dev-asx ARGS="list --json" [RUNNER="/usr/bin/time -l"]; the timer covers only the CLI.
dev-asx: dev-cli
	@$(RUNNER) bin/dev/asx-dev$(EXE) $(ARGS)

# Recomputes captured sessions from the agents' own files; prints counts only.
# AGENT="kimi deepseek" limits it.
dev-audit:
	@python3 -B scripts/audit $(AGENT)

# Claude's files unchanged by a capture (MODE=before, verify), same-named
# transcripts (MODE=duplicates); never prints paths or text.
dev-claude-audit:
	@python3 scripts/claude-audit.py $(MODE)

# Record-kind census over every discovered source, from each provider's catalog;
# prints counts per kind only and never opens a database.
dev-census dev-check: CHANNEL = dev
dev-census:
	@go run $(CHANNEL_FLAG) ./cmd/asx-census

# The same census as a check: fails on undeclared kinds or values, undecodable
# records, missing sources and versions newer than the verified ones.
dev-check:
	@go run $(CHANNEL_FLAG) ./cmd/asx-census -check

# OpenCode schema audit on a copy of its database; prints schema facts and counts only.
dev-opencode-audit:
	python3 scripts/opencode-audit.py

# End-to-end on a fake agent home built from the redacted provider fixtures, in a
# temporary directory the script removes on exit; see docs/dev.md.
stack-test: cli
	$(if $(EXE),powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/stack-test.ps1,scripts/stack-test.sh)
