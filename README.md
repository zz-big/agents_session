# asx

把 Codex、Claude Code 的本地会话统一采集到本地 SQLite：个人检索，任何 agent 都能用 `asx read` 读取其他 agent 的历史会话。macOS 桌面应用 + 命令行；严格只读 agent 数据，不联网。

需要 macOS 11+、Xcode 命令行工具、Go 1.26、Node 22.18+。

## 使用

```bash
make run                   # 启动桌面应用，数据在 ~/.asx/
```

命令行：

```bash
make build
bin/asx projects add .
bin/asx capture
bin/asx list --here
bin/asx read latest --here
```

命令说明见 `bin/asx --help` 与 [docs/client.md](docs/client.md)。

## 开发

```bash
make dev                   # 启动桌面应用，数据在 ~/.asx-dev/
eval "$(make -s dev-env)"  # 当前 shell 的 bin/asx 使用 ~/.asx-dev/
make all                   # 前端 + vet + race 测试 + 构建
make stack-test            # 端到端测试
```

更多命令见 [docs/dev.md](docs/dev.md)，文档索引见 [docs/README.md](docs/README.md)，实现规则见 [AGENTS.md](AGENTS.md)。
