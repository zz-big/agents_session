# 本地开发

## 原则

- 开发环境自成一体：生成的数据、库都在项目的 `.local/dev/`（经 `.git/info/exclude` 忽略），编译产物在 `bin/`，不写项目以外的地方。
- 默认不碰真实数据：采集读的是由测试样例生成的假主目录。只有 `dev-real-*` 读真实 agent 数据，而且只读，库写在单独的 `.local/dev/data-real/`。
- 代码里没有"开发模式"：只有两个环境变量决定路径（见 `internal/config`），开发环境的取值只在 Makefile 里。
- 同一个数据目录同时只允许一个写入进程（App 或 `asx-dev capture`），见 [architecture.md](architecture.md#进程与生命周期)。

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

`asx-dev` 是开发工具，不随产品发布；产品里的命令行 `asx` 仍然只读。`asx-dev` 与桌面 App 跑同一个 `Core`；不带 `-watch` 时在首次对账排空后停止，便于脚本使用。状态里显示 cursor 字节数：它每批都整体重写，是续读一个来源的追加成本。

Claude Code 的只读格式与用量核对：`make dev-real-claude-audit` 只输出聚合格式事实；采集前运行 `MODE=before`，采集后运行 `MODE=verify`。后者核对递归权限/大小/修改时间与会话内容哈希，并独立按响应 ID 取最后用量，与 SQLite 的四类 token 逐条比较；还按原生身份去重后核对有序用户输入摘要，并从每个响应首条记录的原始父链独立核对归属。无法解析的父链单独计数，不当作已验证。清单只保存哈希化路径，位置为 `.local/dev/data-real/claude-before.json`，不读取设置和附件正文。核对期间 agent 自身写入也会使前后对比失败。`MODE=reach` 只统计解析器身份查找（记录、响应、块、调用、输入）回溯到距最新输入多少轮之前，用于决定 cursor 中身份表的保留窗口。

Codex 的只读身份核对：`make dev-real-codex-audit` 统计 rollout 文件的头部与文件名线程 ID 的关系（自己的头部位置、继承的头部、恢复文件、按不同规则取键时的冲突数），只输出计数，不输出路径、ID 或正文；压缩文件经 `zstd -dc` 读取。

需要冷启动验证 Claude 时，可在项目内创建只包含 `.claude` 只读访问别名的独立主目录，并通过 `REAL_ENV` 覆盖 `dev-real-*` 的 `ASX_AGENT_HOME` 和 `ASX_DATA_DIR`，将新库放在 `.local/dev/data-real/` 的独立子目录；不要删除或直接改写已有数据库的内部表来强制重采集。

## 测试工具

`internal/testkit` 只能被测试导入：

- `Gate` 让调用方停在已知位置，测试不用 sleep 控制时序。关闭时 `Wait` 通过 `Arrived` 报告到达并阻塞，直到 `Open` 或 ctx 结束（返回 `ctx.Err()`）；`Open` 放行当前和之后的所有等待者。投递到达信号不能阻塞放行，没人读 `Arrived` 时停住的调用方也能被放行。测试用带期限的 `AwaitArrival`、`Recv`、`Closed`，回归时快速失败而不是挂起。
- 假 provider 读 `<home>/.fake/*.log`：每个文件一个会话，每行一个轮次（一条用户条目），以 `!` 开头的行是坏记录；行长度不限。钩子通过方法设置，引擎运行时也安全；`Gate` 让每次 `Parse` 在计数之后、读取之前停住。
- store 包装可以让 `Apply` 停住或注入失败。和真实存储一样，停住时 context 被取消会让写入失败，所以用可取消 context 提交的调用方会被发现。`SetParkAfter(n)` 在第 n 次成功提交后关闭 `Gate`，下一个 `Apply` 写入前停住，得到确定的“部分已提交”时刻（并发调用方可能多提交几个，至少 n 个）。

## 代码规则检查

`internal/archtest` 负责机器可检查的代码规则，每个检查器都有一个反向测试证明它不是空检查。

- **分层**：`rules` 列出每个包可导入的项目内包，键以 `/*` 结尾时匹配直接子包；未登记的包直接失败。生产文件按规则检查；测试文件还可以导入本包和测试支撑包，生产文件不能导入测试支撑包。
- **agent 数据只读**：接触 agent 文件的包只能读，不能写、建、删、改名、改权限或时间，不能运行程序（agent 的 CLI 可能改它自己的状态或配置），不能联网。检查方式是 `os` 标识符白名单，加禁止导入和禁止方法名清单；新需求要在这里有意识地加入。用 `os.Open` 打开的文件在系统层面只读，检查看不到的写入也会失败。`Truncate` 不在禁止名单里，因为 `time.Time` 也有这个方法，而只读文件上它本来就会失败；`Chmod`、`Chown` 在名单里，因为它们在只读描述符上也能成功。只有 CLI 入口文件能访问参数、标准流和进程退出。`providertest` 构造假 home，不链接进 App，因此豁免。
- **无注释**：Go、C、前端 TS/JS、CSS、HTML 不写注释。例外只有编译指令（`//go:`、`//export`、`//line`）、cgo 前导（`import "C"` 上方的 C 代码）、移植代码的版权行（`// Copyright (c) <年份> …`）和 `/* @vite-ignore */`。前端用词法扫描（区分字符串、模板串、正则字面量与 JSX 闭合标签），单双引号字符串在行尾结束，所以 JSX 文本里的引号最多影响同一行。
- **无中文**：代码文件不含中文及全角标点，测试用的中文写成转义；只豁免仓库根下的 `frontend/dist`、`docs`、`i18n`。
- **文档引用**：`AGENTS.md`、根目录与 `docs/` 下的 Markdown 中，相对链接与锚点必须存在（锚点按 GitHub 规则从标题生成），反引号里以 Test 开头的名字必须是已定义的测试，反引号里的仓库路径必须存在；含 `<`、`*` 的占位路径和生成目录（`frontend/dist`、`frontend/build`）跳过，代码块内不检查。
- **个人数据**：代码与样例中不能有真实 home 路径（只允许 `/Users/me` 等占位）或真实邮箱（只允许 example 域名；`git@host:path` 与 URL 中的用户信息不算邮箱）。`.git/info/asx-private-terms` 每行一个私有词，在代码与文档中都检查；它放在 `.git/info`，词本身不进仓库。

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

真实库查询只通过下面的目标；默认与其他 `dev-real-*` 共用 `.local/dev/data-real/` 的库，查询项目内另一个库时传 `ASX_REAL_DATA_DIR`。目标会先编译，计时器只计 CLI 进程：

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
