# 本地开发

## 原则

- 生产数据在 `~/.asx/`，开发数据在 `~/.asx-dev/`；两者读同一份 agent 数据（只读）。
- 假数据只用于测试：单元测试用临时目录，`make stack-test` 用系统临时目录，结束时删除。
- 路径只由 `internal/config` 的两个环境变量决定；开发环境只设 `ASX_DATA_DIR`，取值在 Makefile。
- 同一个数据目录同时只允许一个写入进程（App、`asx capture` 或 `asx projects add/remove`），见 [architecture.md](architecture.md#进程与生命周期)。

## 目录

```
~/.asx/                 生产库与项目选择（make run、未设环境变量的 bin/asx）
~/.asx-dev/             开发库与项目选择（make dev、make dev-shell 里的 asx）；snapshots/ 为 OpenCode 库快照
bin/                    asx-app、asx
```

## 命令

| 命令 | 作用 |
|---|---|
| `make dev` | 用开发库启动桌面应用；首次用“添加项目文件夹”选择目录 |
| `make dev-shell` | 先编译，再进入子 shell：`asx` 即 `bin/asx`，使用开发库；`exit` 返回 |
| `make dev-asx ARGS="..." [RUNNER="/usr/bin/time -l"]` | 先编译，再对开发库运行一条 `asx` 命令；计时器只计 CLI 进程 |
| `make install` / `make uninstall` | 安装或移除 `~/.local/bin/asx` 与 asx skill，见 [client.md](client.md#命令与-mcp) |
| `make dev-census` | 只读的记录类型统计，见下文 |
| `make dev-claude-audit [MODE=...]` / `dev-codex-audit` / `dev-opencode-audit` | 只读的格式核对，见下文 |
| `make stack-test` | 全链路：生成假数据 → 产品 CLI 选择项目并采集 → 查询 → 检查第二个写入进程被拒绝 |

记录类型统计：`make dev-census` 对每个已安装 agent 发现的全部来源（不限已选项目），按该 provider 的记录目录（[provider.md](provider.md#接口语义)）把每个完整行归为处理、忽略或未知，输出每种类型的行数、来源数与不能解码的行数；只输出类型名与计数，不输出路径、ID 或正文，不打开数据库。`unknown` 里的类型就是要核实并登记的；采集时它们以 `unknown_record` 诊断出现，每个来源每种一条。

Claude Code 的只读格式与用量核对：`make dev-claude-audit` 只输出聚合格式事实；采集前运行 `MODE=before`，采集后运行 `MODE=verify`。后者核对递归权限/大小/修改时间与会话内容哈希，并独立按响应 ID 取最后用量，与 SQLite 的四类 token 逐条比较；还按原生身份去重后核对有序用户输入摘要，并从每个响应首条记录的原始父链独立核对归属。无法解析的父链单独计数，不当作已验证。只比较已采集且源文件仍在的会话；未选项目的会话（`not_selected_sessions`）和源文件已被 agent 删除、库中保留的会话（`retained_without_transcript`）只计数，不算失败。清单只保存哈希化路径，位置为 `~/.asx-dev/claude-before.json`，不读取设置和附件正文。核对期间 agent 自身写入也会使前后对比失败。`MODE=duplicates` 只统计同名主会话文件出现在多个项目目录下的情况（在另一目录恢复会话时 Claude Code 写入的副本，见 [provider.md](provider.md#claude-code)）：按修改时间相邻两两比较，输出组数与每对的布尔/分档事实（较新文件是否以较旧文件的全部记录开头、较旧记录有多少出现在较新文件里、较新文件是否有新记录、`sessionId` 是否相同、首尾工作目录是否不同、较旧文件在副本开始后是否仍在增长）和较新文件首条记录的类型名，不输出路径、ID 或正文。`MODE=reach` 只统计解析器身份查找（记录、响应、块、调用、输入）回溯到距最新输入多少轮之前，用于决定 cursor 中身份表的保留窗口。

Codex 的只读身份核对：`make dev-codex-audit` 统计 rollout 文件的头部与文件名线程 ID 的关系（自己的头部位置、继承的头部、恢复文件、按不同规则取键时的冲突数），只输出计数，不输出路径、ID 或正文；压缩文件经 `zstd -dc` 读取。

OpenCode 的只读结构核对：`make dev-opencode-audit` 先把 `opencode.db` 与 `-wal` 用普通读取复制到开发数据目录下（前后比较大小与修改时间，变化则重试），只打开副本，输出表名、列定义、外键与索引、行数、`time_updated` 是否被原地更新，类型类列的短枚举值，文本列里 JSON 的键路径、值类型和类型类键（`type`、`role`、`status` 等）的短枚举值，`data` 列按行 `type` 分组的键路径，以及每个会话前 12 条消息的类型顺序；不输出正文、路径或 ID。名字像凭据的表（`credential`、`account` 等）只列名字，不读取。副本在结束时删除。

需要冷启动验证 Claude 时，可创建只包含 `.claude` 只读访问别名的独立主目录，运行 `bin/asx` 时直接设置 `ASX_AGENT_HOME` 和 `ASX_DATA_DIR`，把新库放在 `~/.asx-dev/` 的独立子目录；不要删除或直接改写已有数据库的内部表来强制重采集。

## 测试工具

`internal/testkit` 只能被测试导入：

- `Gate` 让调用方停在已知位置，测试不用 sleep 控制时序。关闭时 `Wait` 先投递一个到达信号再阻塞，直到 `Open` 或 ctx 结束（返回 `ctx.Err()`）；`Open` 放行当前和之后的所有等待者。投递到达信号不能阻塞放行，没人等待到达时停住的调用方也能被放行。测试用带期限的 `AwaitArrival`、`Recv`、`Closed`，回归时快速失败而不是挂起。
- 假 provider 读 `<home>/.fake/*.log`：每个文件一个会话，每行一个轮次（一条用户条目），以 `!` 开头的行是坏记录；行长度不限。`Identify` 把每个会话归到 `<home>/.fake`，需要其他归属的测试包装它覆盖该方法。钩子通过方法设置，引擎运行时也安全；`Gate` 让每次 `Parse` 在计数之后、读取之前停住。
- store 包装可以让 `Apply` 停住或注入失败。和真实存储一样，停住时 context 被取消会让写入失败，所以用可取消 context 提交的调用方会被发现。`SetParkAfter(n)` 在第 n 次成功提交后关闭 `Gate`，下一个 `Apply` 写入前停住，得到确定的“部分已提交”时刻（并发调用方可能多提交几个，至少 n 个）。
- `TempStore(t)` 在 `t.TempDir()` 里打开一个可写 SQLite 库，测试结束时关闭；测试与 `providertest` 都用它，存储只有一份实现。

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

```bash
make dev-shell
asx projects add .
asx capture
asx list --here --json
asx search 解析 --json
asx read latest~1 --here --json
exit
make dev-asx ARGS="stats --by day --json" RUNNER="/usr/bin/time -l"
```

## Desktop 前端工程

需要已有 Node >=22.18 与 npm；纯 TypeScript 行为测试使用 Node 内置类型擦除，但正式类型检查仍由 TypeScript 执行（[Node 官方说明](https://nodejs.org/api/typescript.html#type-stripping)）。首次构建需从 registry 安装锁定的开发依赖；生成的 App 不使用 CDN、模型 SDK 或远程资源。

- `make frontend`：锁文件安装 → 类型检查 → 领域与组件静态测试 → 重建 `frontend/dist`。依赖只在 `package.json` 或 `package-lock.json` 变化时重装。
- `make all`：前端完成后运行 Go 检查、race 测试并构建。
- `make build` / `make run` / `make dev`：重建 `frontend/dist`（不跑前端检查），再构建/运行。
- `npm --prefix frontend test`：已安装依赖时单独验证前端行为。组件测试在 `frontend/build/component-tests` 生成临时 SSR 产物，不监听端口。

前端通过 Wails 读取实际 App 服务；`make dev` 使用开发库，未选项目时引导添加项目文件夹。失败直接显示，不回落假数据。`projects.json` 与数据库都在对应 DataDir。

应用内置的签名 Node 可能无法加载 Rollup 原生构建模块；可改用已安装的普通 Node 发行版（如 Homebrew Node 22）。必要时在命令环境调整 PATH 选择已有 Node，不修改可执行文件签名或系统安全设置。
