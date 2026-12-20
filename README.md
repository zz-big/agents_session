<p align="center"><img src="docs/images/icon.png" width="128" alt="asx icon"></p>

<h1 align="center">asx</h1>

<p align="center">English | <a href="README.zh-CN.md">简体中文</a></p>

asx indexes your local coding-agent sessions on macOS and Windows so you can search them and continue them in another agent or on another machine.

Supported agents: Codex, Claude Code, OpenCode, Grok Build, Kimi, DeepSeek Harness, Antigravity.

![asx](docs/images/screenshot.png)

## Features

- One searchable history across agents, grouped by project.
- `asx read` gives an agent the prompts and conclusions of an earlier session; the bundled skill tells agents when to use it.
- Query your other computers over Tailscale; nothing is synced.
- Read-only: agent files are never modified. No telemetry; no network unless remote access is enabled.

## Install

### macOS

Requires macOS 12 or later.

1. Download the `.dmg` from **Releases** on this repository's GitHub page, open it and drag asx to Applications.
2. Open asx. It is not notarized by Apple, so macOS blocks the first launch: close the warning, then choose **Open Anyway** under **System Settings > Privacy & Security**.
3. Choose project folders, and install the skill from Settings.

asx links its command to `~/.local/bin/asx`; add `~/.local/bin` to your `PATH` if it is not there. asx never checks for updates: to update, quit it from the menu bar and replace the app with a newer download.

To uninstall, choose **Uninstall** under **Settings > General**, optionally deleting its data too; the app moves itself to the Trash.

To build it yourself instead, with Xcode command line tools, Go 1.26 and Node 22.18+:

```bash
make install-app  # installs to ~/Applications
```

### Windows

Requires Windows with Microsoft Edge WebView2 Runtime. Build from source with Go 1.26, Node 22.18+, and GNU Make under Git Bash or Cygwin.

```bash
make app
```

Extract the ZIP in `bin/release` and open `asx-app.exe`. Keep `asx.exe` in the same directory. Choose project folders and install the skill from Settings. The app creates a command launcher in `~/.local/bin`; add that directory to `PATH`. To uninstall, use Settings > General > Uninstall, then remove the portable application folder.

## Usage

```bash
asx list
asx read latest
asx search "migration"
```

See `asx --help`.

## Development

```bash
make dev        # run asx-dev, the dev app with its own database
make dev-shell  # open a shell with the asx-dev command; exit leaves
make dev-check  # after an agent updates: report formats asx does not know yet
make all        # checks, tests and build
```

See [docs/dev.md](docs/dev.md) and [AGENTS.md](AGENTS.md).

## License

[MIT](LICENSE). Third-party notices: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Not affiliated with the makers of the supported agents. Security: [SECURITY.md](SECURITY.md).
