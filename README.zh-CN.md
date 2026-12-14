# asx

[English](README.md) | 简体中文

把 Codex、Claude Code、OpenCode、Grok Build（原 Cursor）、Kimi、DeepSeek Harness 的本地会话统一采集到本地 SQLite：个人检索，任何 agent 都能用 `asx read` 读取其他 agent 的历史会话。macOS 桌面应用 + 命令行；严格只读 agent 数据，默认不联网（只在你开启远程查询时经 Tailscale 连接自己的设备）。

需要 macOS 11+、Xcode 命令行工具、Go 1.26、Node 22.18+。

## 开发（数据在 `~/.asx-dev/`）

启动 App：

```bash
make dev
```

命令行：先进入开发 shell，再直接用 `asx`，`exit` 退出（命令说明见 `asx --help` 与 [docs/client.md](docs/client.md)）：

```bash
make dev-shell
asx projects add .
asx capture
asx list --here
asx read latest --here
```

测试：

```bash
make all          # 前端 + vet + race 测试 + 构建
make stack-test   # 端到端测试
```

更多命令见 [docs/dev.md](docs/dev.md)，文档索引见 [docs/README.md](docs/README.md)，实现规则见 [AGENTS.md](AGENTS.md)。
