<p align="center"><img src="docs/images/icon.png" width="128" alt="asx icon"></p>

<h1 align="center">asx</h1>

<p align="center">English | <a href="README.zh-CN.md">简体中文</a></p>

asx indexes your local coding-agent sessions on macOS so you can search them and continue them in another agent or on another machine.

Supported agents: Codex, Claude Code, OpenCode, Grok Build, Kimi, DeepSeek Harness, Antigravity.

![asx](docs/images/screenshot.png)

## Features

- One searchable history across agents, grouped by project.
- `asx read` gives an agent the prompts and conclusions of an earlier session; the bundled skill tells agents when to use it.
- Query your other Macs over Tailscale; nothing is synced.
- Read-only: agent files are never modified. No telemetry; no network unless remote access is enabled.

## Install

Requires macOS 12+, Xcode command line tools, Go 1.26 and Node 22.18+.

```bash
make install-app
```

Open asx from `~/Applications`, choose project folders, and install the skill from Settings.

## Usage

```bash
asx list
asx read latest
asx search "migration"
```

See `asx --help`.

## Development

```bash
make dev        # run the app on a separate dev database
make dev-shell  # open a shell with asx-dev, the dev CLI on that database; exit leaves
make dev-check  # after an agent updates: report formats asx does not know yet
make all        # checks, tests and build
```

See [docs/dev.md](docs/dev.md) and [AGENTS.md](AGENTS.md).

## License

[MIT](LICENSE). Third-party notices: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Not affiliated with the makers of the supported agents. Security: [SECURITY.md](SECURITY.md).
