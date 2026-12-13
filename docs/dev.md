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

`bin/asx --help` 及 `bin/asx <command> --help` 显示命令和参数，不要求数据库存在。各命令接受位置参数前后的选项，`--` 结束选项解析；`list/search/stats` 共用过滤参数。退出码：0 成功，1 运行失败，2 用法错误；错误写 stderr。`list/search` 的文本输出提供下一页命令，JSON 返回 `next`；`show/export` 自动读完条目页，导出只写 stdout，文件重定向由调用者负责。流式输出中途失败可能留下不完整文档，调用者需检查退出码。

未知字段以 `unknown/null` 表示；`stats` 明确输出已知小计和未知轮次数，不把小计冒充完整用量。文本时间用本地时区，JSON 用 UTC。`show` 默认折叠推理和工具结果，`--full` 展示存储正文。`status.database_bytes` 仅计算主数据库文件。`doctor` 即使数据库缺失、损坏或版本不匹配仍报告探测结果并返回 0；查询命令返回 1，不建库，由 App 创建或重建。

CLI 不获取写锁，可以与 App 同时查询已提交的 WAL 数据；跨页读取不是一致事务快照。需要静态导出时，先暂停采集并确认当前批次结束。CLI 不修改主数据库和应用文件，但 SQLite 只读连接可能创建或修改派生库自身的 `-wal/-shm` 协调文件；这不适用于 agent 源文件，后者始终只读。实现验收及内存边界见 [H-report.md](tasks/H-report.md)。


## Agent 历史读取

`asx read` 默认只展示每轮用户输入和最后一条助手回复，先脱敏，再按 UTF-8 字节截断。多个会话各自受预算限制；预算为正文加每轮固定成本，不是最终文件大小上限。恢复命令不属于此功能。

```bash
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx read claudecode/session-main --json
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx read codex/session-old claudecode/session-main --tools
ASX_AGENT_HOME="$PWD/.local/dev/home" ASX_DATA_DIR="$PWD/.local/dev/data" bin/asx read claudecode/session-main --turn 1 --full
make dev-real-asx ARGS="read latest~1 --here --json"
```

`--replies all` 展示中间回复；`--tools` 仅增加工具调用摘要，不读取工具结果正文。`--turn N --full` 读取该轮全部存储正文并绕过字节限制，仍默认脱敏；`--raw` 才关闭脱敏。用法错误始终脱敏，参数合法解析后才允许原样输出运行时错误。敏感会话 ID 的展开命令会隐藏，避免从截断标记泄露。

`--here` 也适用于 `list/search`；按启动时的绝对工作目录及子目录匹配，大小写敏感，不跟随仓库的其他 worktree。read 的过滤参数只用于解析 `latest` / `latest~N`（在 agent 内运行时 `latest` 通常是当前会话本身，上一个是 `latest~1`），显式 `agent/ID` 引用直接读取；同一命令中的所有 `latest~N` 共用一次列表查询，解析期间新增会话不会让相对位置漂移；重复引用去重后保留输入顺序。

默认窗口读取完成后才开始输出该会话，检测到元数据变化时重试一次并标记 changed；完整轮次模式开始输出后不重试。来源删除或输出失败可能使整个命令失败，已输出部分不能撤回。每个会话输出后刷新，失败后不读取下一个会话。脱敏是有限的格式启发式（规则见 `internal/redact`：凭据赋值按键名判断；像变量名的裸值默认按代码保留，只在 env、export、`--flag`、header、URL 查询参数（整个编码值）、YAML 映射等数据语境中脱敏；另有 Bearer 与已知密钥格式），不保证识别所有机密；结果及边界见 [I-report.md](tasks/I-report.md)。

明确的 shell `-c` 命令（sh/bash/dash/zsh/ksh，支持与 i/l 组合）开头的大写 env 赋值只取一个词；大写键本身不作为 shell 命令的证据。普通引号字段参数中的凭据值按整个字符串处理，以对应的闭合引号为边界，不推断内部是否为表单；其中的 `&`、`#` 和百分号编码会一并脱敏，即使凭据前面还有普通字段。实际 URL 的查询参数仍保留后续参数和 fragment。YAML 独立普通标量中的紧邻 `#` 属于值，空白后的 `#` 才作为注释保留。边界扫描是保守的词法子集，不是完整 shell/YAML 解析器。

## Desktop 前端工程

需要已有 Node >=22.18 与 npm；纯 TypeScript 行为测试使用 Node 内置类型擦除，但正式类型检查仍由 TypeScript 执行（[Node 官方说明](https://nodejs.org/api/typescript.html#type-stripping)）。首次构建需从 registry 安装锁定的开发依赖；生成的 App 不使用 CDN、模型 SDK 或远程资源。

- `make frontend`：锁文件安装 → 类型检查 → 领域与组件静态测试 → 重建 `frontend/dist`。
- `make all`：前端完成后运行 Go 检查、race 测试并构建。
- `make app` / `make dev-app`：先生成最新前端，再构建/运行桌面。
- `npm --prefix frontend test`：已安装依赖时单独验证前端行为。组件测试在 `frontend/build/component-tests` 生成临时 SSR 产物，不监听端口。

当前入口通过 Wails 读取实际 App 服务；无选择时打开项目选择，确认保存后才启动对应项目采集。开发启动仍指向隔离假主目录，但不再使用 demo 桥接。失败直接显示，不回落假数据。projects.json 与数据库都在对应 DataDir；旧库缺失设置也不会自动采集全部。独立设计原型仍单独维护；正式工程只逐批交付已有行为，不发布未实现的辅助页面控件。

应用内置的签名 Node 可能无法加载 Rollup 原生构建模块；本机使用已经安装的普通 Node 发行版（本轮 Homebrew Node 22.23.1）验证通过。必要时在命令环境调整 PATH 选择已有 Node，不修改可执行文件签名或系统安全设置。
