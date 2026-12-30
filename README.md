<p align="center"><img src="docs/images/icon.png" width="128" alt="asx icon"></p>

<h1 align="center">asx</h1>

<p align="center">English | <a href="README.zh-CN.md">简体中文</a></p>

asx indexes your local coding-agent sessions so you can search them and continue them in another agent or on another machine.

Supported agents: Codex, Claude Code, OpenCode, Grok Build, Kimi, DeepSeek Harness, Antigravity, Pi.

![asx](docs/images/screenshot.png)

## Features

- One searchable history across agents, grouped by project.
- `asx read` gives an agent the prompts and conclusions of an earlier session; the bundled skill tells agents when to use it.
- Query your other computers over Tailscale; nothing is synced.
- Read-only: agent files are never modified. No telemetry; no network unless remote access is enabled.

## Platforms

| Platform | What you get | Download |
|---|---|---|
| macOS 12+ (Apple silicon, Intel) | Menu bar app and the `asx` command | `asx-<version>.dmg` |
| Windows 10/11 (x64) | Tray app and the `asx` command | `asx-<version>-windows-amd64.zip` |
| Linux (amd64, arm64) | The `asx` command only | `asx-<version>-linux-<arch>.tar.gz` |

## Install

macOS and Linux:

```bash
curl -fsSL https://github.com/zz-big/agents_session/releases/latest/download/install.sh | sh
```

Windows, in PowerShell:

```powershell
irm https://github.com/zz-big/agents_session/releases/latest/download/install.ps1 | iex
```

The script downloads the latest release for your system, checks its SHA-256 and installs:

- **macOS**: the app in `~/Applications`, or over your existing copy if it is only in `/Applications`, and a link to the `asx` command.
- **Windows**: the app in `%LOCALAPPDATA%\Programs\asx` with a Start menu entry. The app adds the `asx` command when you open it.
- **Linux**: the `asx` command and the skill.

The `asx` command goes in `~/.local/bin`. If your terminal cannot find it, add that folder to your `PATH`.

### Get started

- **macOS and Windows**: open asx, choose project folders, and install the skill from Settings. Windows needs the Microsoft Edge WebView2 Runtime, included with Windows 11 and most Windows 10 installs.
- **Linux**: there is no desktop app. Choose projects and keep the index current:

  ```bash
  asx projects add ~/code/my-project
  asx capture --watch
  ```

### Update

asx does not check for updates on its own. **Settings > About** shows your version and links to the [latest release](https://github.com/zz-big/agents_session/releases/latest); in a terminal, `asx --version` prints it.

To update, quit asx (on Linux, stop `asx capture --watch`), run the install command again, then open asx again. Your settings in `~/.asx` are kept. Some versions rebuild the index from the agents' own files; sessions whose files the agent has already deleted cannot be rebuilt.

### Uninstall

- **macOS and Windows**: choose **Uninstall** under **Settings > General**, optionally deleting the data too. The macOS app moves itself to the Trash; on Windows, delete the app folder and its Start menu entry afterwards.
- **Linux**: delete `~/.local/bin/asx`, `~/.agents/skills/asx` and the `~/.claude/skills/asx` link. Delete `~/.asx` too if you want the data gone.

<details>
<summary>Install by hand</summary>

Download the file for your platform from the latest release under **Releases** on this repository's GitHub page; each file has a `.sha256` next to it.

- **macOS**: open the `.dmg` and drag asx to Applications. The app is not notarized by Apple, so macOS blocks the first launch of a downloaded copy: close the warning, then choose **Open Anyway** under **System Settings > Privacy & Security**.
- **Windows**: extract the ZIP to a folder and open `asx-app.exe`; keep `asx.exe` in the same folder. The app is not signed, so SmartScreen may warn: choose **More info > Run anyway**.
- **Linux**:

  ```bash
  tar xzf asx-<version>-linux-<arch>.tar.gz
  cd asx-<version>-linux-<arch>
  install -Dm755 asx ~/.local/bin/asx
  install -Dm644 SKILL.md ~/.agents/skills/asx/SKILL.md
  mkdir -p ~/.claude/skills && ln -sfn ~/.agents/skills/asx ~/.claude/skills/asx
  ```

</details>

## Usage

```bash
asx list
asx read latest
asx search "migration"
```

See `asx --help`.

## Build from source

Requires Go 1.26, Node 22.18+ and GNU Make, plus:

| Platform | Also needs | Build and install |
|---|---|---|
| macOS | Xcode command line tools | `make install-app` installs `asx.app` to `~/Applications` |
| Windows | Git Bash or Cygwin for Make; MinGW-w64 GCC for the race tests | `make app` writes the ZIP to `bin/release` |
| Linux | GCC for the race tests | `make install` installs `asx` to `~/.local/bin` and the skill |

`make install` also works on macOS for the command and skill alone.

## Development

Development builds are named `asx-dev` and use their own database in `~/.asx-dev`; they read the same agent files as asx and never write them.

```bash
make dev         # run the asx-dev app (macOS, Windows)
make dev-shell   # open a shell with the asx-dev command; exit leaves
make dev-check   # after an agent updates: report formats asx does not know yet
make all         # frontend checks, vet, race tests and build
make stack-test  # end to end on a fake agent home
```

See [docs/dev.md](docs/dev.md) for every command, CI and releases, and [AGENTS.md](AGENTS.md) for the rules of the codebase.

## License

[MIT](LICENSE). Third-party notices: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Not affiliated with the makers of the supported agents. Security: [SECURITY.md](SECURITY.md).
