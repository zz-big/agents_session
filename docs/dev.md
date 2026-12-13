# 本地开发

## 原则

- 开发环境自成一体：生成的数据、库都在项目的 `.local/dev/`（经 `.git/info/exclude` 忽略），编译产物在 `bin/`，不写项目以外的地方。
- 默认不碰真实数据：采集读的是由测试样例生成的假主目录。只有 `dev-real-*` 读真实 agent 数据，而且只读，库写在单独的 `.local/dev/data-real/`。
- 代码里没有"开发模式"：只有两个环境变量决定路径（见 `internal/config`），开发环境的取值只在 Makefile 里。
- 同一个数据目录同时只允许一个写入进程（App 或 `asx-dev capture`），第二个直接报错；进程崩溃时锁自动释放。

## 目录

```
.local/dev/home/        假的 agent 主目录（由 make dev-seed 生成）
.local/dev/data/        假数据的库
.local/dev/data-real/   真实数据（只读采集）的库
bin/                    asx-app、asx、asx-dev
```

## 命令

| 命令 | 作用 |
|---|---|
| `make dev-seed` | 用 Codex 与 Claude Code 测试样例生成假主目录 |
| `make dev-projects` / `dev-select-projects` | 查看假数据候选 / 明确选择所有当前假数据目录 |
| `make dev-capture` / `dev-watch` | 按已保存范围无界面采集一遍后退出 / 持续监听 |
| `make dev-real-projects [ARGS="-select-all或-clear"]` | 查看真实候选；仅显式传参才保存真实采集范围 |
| `make dev-status` / `dev-sessions` | 来源、会话、错误、诊断数量 / 最近的会话 |
| `make dev-search Q="..." [FIELDS=user_input,tool]` | 搜索 |
| `make dev-app` | 用假数据启动桌面应用 |
| `make dev-real-app` | 用真实 agent 主目录启动桌面，库与项目选择保存在 `.local/dev/data-real/`；未选项目不采集正文 |
| `make dev-real-capture` / `dev-real-status` / `dev-real-search Q="..."` | 同上，读真实数据 |
| `make dev-reset` | 清空 `.local/dev` 下的假主目录和两个库 |
| `make stack-test` | 全链路：生成假数据 → 真实组件采集 → 查询 → 检查第二个写入进程被拒绝 |

`asx-dev` 是开发工具，不随产品发布；产品里的命令行 `asx` 仍然只读。

Claude Code 的只读格式与用量核对：`make dev-real-claude-audit` 只输出聚合格式事实；采集前运行 `MODE=before`，采集后运行 `MODE=verify`。后者核对递归权限/大小/修改时间与会话内容哈希，并独立按响应 ID 取最后用量，与 SQLite 的四类 token 逐条比较；还按原生身份去重后核对有序用户输入摘要，并从每个响应首条记录的原始父链独立核对归属。无法解析的父链单独计数，不当作已验证。清单只保存哈希化路径，位置为 `.local/dev/data-real/claude-before.json`，不读取设置和附件正文。核对期间 agent 自身写入也会使前后对比失败。`MODE=reach` 只统计解析器身份查找（记录、响应、块、调用、输入）回溯到距最新输入多少轮之前，用于决定 cursor 中身份表的保留窗口。

Codex 的只读身份核对：`make dev-real-codex-audit` 统计 rollout 文件的头部与文件名线程 ID 的关系（自己的头部位置、继承的头部、恢复文件、按不同规则取键时的冲突数），只输出计数，不输出路径、ID 或正文；压缩文件经 `zstd -dc` 读取。

需要冷启动验证 Claude 时，可在项目内创建只包含 `.claude` 只读访问别名的独立主目录，并通过 `REAL_ENV` 覆盖 `dev-real-*` 的 `ASX_AGENT_HOME` 和 `ASX_DATA_DIR`，将新库放在 `.local/dev/data-real/` 的独立子目录；不要删除或直接改写已有数据库的内部表来强制重采集。

## 产品 CLI

命令行为（退出码、分页、未知值、并发读取）见 [client.md](client.md#命令行行为)。

先用假主目录采集，再查询同一个库：

```bash
make dev-seed dev-select-projects dev-capture cli
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx list --json
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx search prompt --limit 2
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx show claudecode session-main --turn 1 --full
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx export claudecode session-main --format json
```

真实库查询只通过下面的目标；默认库为冷回填验收库，覆盖 `ASX_REAL_DATA_DIR` 可选择另一个项目内真实采集库。目标会先编译，计时器只计 CLI 进程：

```bash
make dev-real-asx ARGS="list --json"
make dev-real-asx ARGS="search 解析 --json"
make dev-real-asx ARGS="stats --by day --json" RUNNER="/usr/bin/time -l"
make dev-real-asx ARGS="status --json"
make dev-real-asx ARGS="doctor --json"
```

## Agent 历史读取

行为与参数语义见 [client.md](client.md)。

```bash
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx read claudecode/session-main --json
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx read codex/session-old claudecode/session-main --tools
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx read claudecode/session-main --turn 1 --full
make dev-real-asx ARGS="read latest~1 --here --json"
```

## Desktop 前端工程

需要已有 Node >=22.18 与 npm；纯 TypeScript 行为测试使用 Node 内置类型擦除，但正式类型检查仍由 TypeScript 执行（[Node 官方说明](https://nodejs.org/api/typescript.html#type-stripping)）。首次构建需从 registry 安装锁定的开发依赖；生成的 App 不使用 CDN、模型 SDK 或远程资源。

- `make frontend`：锁文件安装 → 类型检查 → 领域与组件静态测试 → 重建 `frontend/dist`。
- `make all`：前端完成后运行 Go 检查、race 测试并构建。
- `make app` / `make dev-app`：先生成最新前端，再构建/运行桌面。
- `npm --prefix frontend test`：已安装依赖时单独验证前端行为。组件测试在 `frontend/build/component-tests` 生成临时 SSR 产物，不监听端口。

前端通过 Wails 读取实际 App 服务；`make dev-app` 指向隔离假主目录，未选项目时打开项目选择。失败直接显示，不回落假数据。`projects.json` 与数据库都在对应 DataDir。

应用内置的签名 Node 可能无法加载 Rollup 原生构建模块；可改用已安装的普通 Node 发行版（如 Homebrew Node 22）。必要时在命令环境调整 PATH 选择已有 Node，不修改可执行文件签名或系统安全设置。
