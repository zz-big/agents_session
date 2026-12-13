# asx

把 Codex、Claude Code、OpenCode、Grok Build（原 Cursor）、Kimi、DeepSeek Harness 的本地会话统一采集到本地 SQLite：个人检索，任何 agent 都能用 `asx read` 读取其他 agent 的历史会话。macOS 桌面应用 + 命令行；严格只读 agent 数据，不联网。

需要 macOS 11+、Xcode 命令行工具、Go 1.26、Node 22.18+。

## 给 agent 用

```bash
make install      # asx 装到 ~/.local/bin，skill 装到 ~/.agents/skills（Claude Code 经软链接）
```

装好后 Codex、Claude Code 会按 skill 调用 `asx` 读取之前的会话；数据在 `~/.asx/`，先用 App 或 `asx projects add .` + `asx capture` 采集。`make uninstall` 移除。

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
