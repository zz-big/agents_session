# asx

English | [简体中文](README.zh-CN.md)

asx collects local sessions from Codex, Claude Code, OpenCode, Grok Build (formerly Cursor), Kimi and DeepSeek Harness into one local SQLite database: search them yourself, and let any agent read another agent's earlier sessions with `asx read`. A macOS desktop app plus a command line; agent data is strictly read-only, and nothing goes over the network unless you turn on remote queries between your own devices over Tailscale.

Requires macOS 11+, the Xcode command line tools, Go 1.26 and Node 22.18+.

## Development (data in `~/.asx-dev/`)

Start the app:

```bash
make dev
```

Command line: enter the dev shell, then use `asx` directly; `exit` leaves it (see `asx --help` and [docs/client.md](docs/client.md) for the commands):

```bash
make dev-shell
asx projects add .
asx capture
asx list --here
asx read latest --here
```

Tests:

```bash
make all          # frontend + vet + race tests + build
make stack-test   # end-to-end test
```

More commands are in [docs/dev.md](docs/dev.md), the docs index is [docs/README.md](docs/README.md) (docs are in Chinese), and the implementation rules are in [AGENTS.md](AGENTS.md).
