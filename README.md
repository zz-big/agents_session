# asx

English | [简体中文](README.zh-CN.md)

Find and continue your earlier coding-agent sessions, whichever agent they ran in.

asx collects the local sessions of Codex, Claude Code, OpenCode, Grok Build (formerly Cursor), Kimi and DeepSeek Harness into one SQLite database on your Mac. You can browse and search them in a desktop app, and any agent can read another agent's earlier session with `asx read`, so switching agents or machines does not mean starting over.

## What it does

- **One history for every agent.** Sessions from all supported agents, grouped by the project folders you choose.
- **Hand work between agents.** An installed skill tells your agents when to run `asx read`; they get what was asked and what was concluded, not the whole transcript.
- **Desktop app and command line.** Read, search and export in the app; `list`, `search`, `read`, `stats` and `export` from the shell.
- **Your other Macs.** Query a session on another of your machines over Tailscale, without syncing any data.

## Privacy

- **Agent data is read-only.** asx never writes, moves or deletes agent files or settings, never runs an agent, and installs no hooks. The only thing it adds to an agent folder is its own `asx` skill, when you ask for it.
- **Nothing leaves your Mac by default.** No telemetry, no update checks, no open ports. The network is used only when you turn on remote queries between your own Tailscale devices, and only devices of your own Tailscale account are let in.
- **Only what you choose.** Nothing is captured until you select project folders.
- **Redacted output.** `asx read` and search snippets hide credentials by default ([details, in Chinese](docs/privacy.md)).

The database holds derived data only, in `~/.asx`; deleting it loses nothing that the agents still have.

## Install

There are no prebuilt releases yet; build from source. You need macOS 12+, the Xcode command line tools, Go 1.26 and Node 22.18+.

```bash
make install-app   # builds asx.app and installs it in ~/Applications
```

Open asx from `~/Applications`. On first start it links the `asx` command into `~/.local/bin` (if nothing is there yet), and its settings install the asx skill for your agents. `make uninstall-app` removes it.

The app is signed only for your own Mac and is not notarized, so build it on the Mac that runs it. For the command line alone, `make install` puts `asx` in `~/.local/bin` and installs the skill; `make uninstall` undoes it.

## Use

In the app, choose your project folders, then browse and search. From the shell:

```bash
asx projects add ~/code/my-project   # choose what to capture
asx capture                          # capture once (the app keeps capturing while it runs)
asx list --here                      # sessions in this folder, newest first
asx read latest~1 --here             # what the previous session asked and concluded
asx search "migration"
```

Run `asx --help` for every command. Remote queries: turn on "Allow access" in the app settings (or run `asx remote serve`) on one Mac, then `asx remote add <name>` and `asx list --machine <name>` on another.

## Development

Development commands use a separate database in `~/.asx-dev/` and read the same agent data, read-only:

```bash
make dev          # the app on the dev database
make dev-shell    # a shell where asx uses the dev database
make all          # frontend checks, vet, race tests and build
make stack-test   # end-to-end test on fake agent data
```

More commands are in [docs/dev.md](docs/dev.md), the docs index is [docs/README.md](docs/README.md) (the docs are in Chinese), and the rules for changing the code are in [AGENTS.md](AGENTS.md).

## License

[MIT](LICENSE). Ported code and the bundled agent icons are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). asx is not affiliated with or endorsed by the makers of the agents it reads; their names and icons belong to their owners.

Report security issues as described in [SECURITY.md](SECURITY.md).
