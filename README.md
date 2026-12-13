# asx

把 Codex、Claude Code 的本地会话统一采集到本地 SQLite：个人检索，任何 agent 都能用 `asx read` 读取其他 agent 的历史会话。macOS 桌面应用 + 只读命令行；严格只读 agent 数据，不联网。

需要 macOS 11+、Xcode 命令行工具、Go 1.26、Node 22.18+。

## 本地开发

默认只用假数据（由测试样例生成，都在 `.local/dev/` 下）：

```bash
make dev-seed dev-select-projects   # 生成假 agent 主目录并选中全部假项目
make dev-app                        # 启动桌面应用
```

命令行：

```bash
make dev-capture cli
export ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data"
bin/asx list
bin/asx read latest
```

读取真实 agent 数据（只读，库在 `.local/dev/data-real/`）：

```bash
make dev-real-app                   # 在项目选择页勾选要采集的项目
```

## 构建与检查

```bash
make all          # 前端 + vet + race 测试 + 构建，产物在 bin/
make stack-test   # 端到端测试
```

更多命令见 [docs/dev.md](docs/dev.md)，文档索引见 [docs/README.md](docs/README.md)，实现规则见 [AGENTS.md](AGENTS.md)。
