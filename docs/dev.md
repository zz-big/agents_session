# 本地开发

开发命令使用开发库 `~/.asx-dev/`（取值在 Makefile），与生产库 `~/.asx/` 读同一份 agent 数据，只读；路径规则与单写入进程见 [architecture.md](architecture.md#进程与生命周期)。假数据只用于测试：单元测试用临时目录，`make stack-test` 用系统临时目录并在结束时删除。

## 命令

| 命令 | 作用 |
|---|---|
| `make dev` | 用开发库启动桌面应用；首次用“添加项目”选择目录 |
| `make dev-shell` | 先编译，再进入子 shell：`asx` 即 `bin/asx`，使用开发库；`exit` 返回 |
| `make dev-asx ARGS="..." [RUNNER="/usr/bin/time -l"]` | 先编译，再对开发库运行一条 `asx` 命令；计时器只计 CLI 进程 |
| `make install` / `make uninstall` | 安装或移除 `~/.local/bin/asx` 与 asx skill，见 [client.md](client.md#命令与-mcp) |
| `make dev-census` | 记录类型统计，见下文 |
| `make dev-claude-audit [MODE=...]` / `dev-codex-audit` / `dev-opencode-audit` | 格式核对，见下文 |
| `make stack-test` | 全链路：生成假数据 → 产品 CLI 选择项目并采集 → 查询 → 检查第二个写入进程被拒绝 |
| `go test ./internal/provider/<agent> -update` | 重写该 provider 的 golden 文件 |

构建需要 macOS、Go（版本以 `go.mod` 为准）与 Xcode 命令行工具（Wails 需要 cgo）；最低 macOS 版本由 Makefile 的 `MACOS_MIN` 统一设置。

核对命令（`dev-census` 与各 `*-audit`）只读 agent 数据，只输出类型名、计数或布尔事实，**不输出路径、ID 或正文**，不读设置与附件正文；每个模式统计什么以 Makefile 与 `cmd/asx-census`、`scripts/` 中的实现为准。

- `make dev-census` 按记录目录统计全部来源（不限已选项目）的每种记录类型；`unknown` 里的类型就是要核实并登记的。
- `make dev-claude-audit MODE=before` / `MODE=verify` 在采集前后比较 agent 文件未被改动，并独立重算用量、用户输入与归属与开发库比较；核对期间 agent 自己写入也会使比较失败。`MODE=duplicates` 用于[恢复会话同名文件](provider.md#claude-code)的判断，`MODE=reach` 用于决定 cursor 身份表的保留窗口。
- `make dev-opencode-audit` 只打开库的副本（结束时删除），名字像凭据的表只列名字、不读取。

需要冷启动验证时，建一个只含所需 agent 目录只读别名的独立主目录，运行 `bin/asx` 时直接设置 `ASX_AGENT_HOME` 和 `ASX_DATA_DIR`，新库放在 `~/.asx-dev/` 的独立子目录；不要删除或改写已有数据库的内部表来强制重采集。

## 测试工具

`internal/testkit` 只能被测试导入，用法以其源码与调用处为准：

- `Gate` 让调用方停在已知位置，测试不用 sleep 控制时序；等待都带期限，回归时快速失败而不是挂起。
- 假 provider 读 `<home>/.fake/*.log`（每个文件一个会话，每行一个轮次，`!` 开头是坏记录），钩子在引擎运行时也可安全设置。
- store 包装可以让 `Apply` 停住或注入失败；`SetParkAfter(n)` 得到确定的“部分已提交”时刻。停住时 context 被取消会让写入失败，和真实存储一样。
- `TempStore(t)` 打开临时 SQLite 库；测试与 `providertest` 都用它，存储只有一份实现。

## 代码规则检查

`internal/archtest` 负责机器可检查的代码规则，每个检查器都有反向测试证明它不是空检查。检查范围与豁免以源码为准；理由：

- **分层**：每个包在 `rules` 里登记可导入的项目内包，未登记直接失败；生产文件不能导入测试支撑包。
- **agent 数据只读**：接触 agent 文件的包只能读，不能写、建、删、改名、改权限或时间，不能运行程序（agent 的 CLI 可能改它自己的状态），不能联网。用 `os` 标识符白名单加禁止清单检查，新需求要有意识地加入。`Truncate` 不在禁止名单里（`time.Time` 也有这个方法，只读文件上本来就会失败）；`Chmod`、`Chown` 在名单里（只读描述符上也能成功）。`providertest` 构造假 home、不链接进 App，因此豁免。
- **无注释**：例外只有编译指令、cgo 前导、移植代码的版权行和 `/* @vite-ignore */`。
- **无中文**：只豁免仓库根下的 `frontend/dist`、`docs`、`i18n`；测试里的中文写成转义。
- **文档引用**：相对链接与锚点必须存在，反引号里的 Test 名与仓库路径必须存在。
- **个人数据**：不能有真实 home 路径或真实邮箱；`.git/info/asx-private-terms` 每行一个私有词，词本身不进仓库。

## Desktop 前端工程

需要 Node >=22.18 与 npm（测试用 Node 内置类型擦除，类型检查仍由 TypeScript 执行）。首次构建从 registry 安装锁定的开发依赖；生成的 App 不使用任何远程资源。

- `make frontend`：锁文件安装 → 类型检查 → 领域与组件静态测试 → 重建 `frontend/dist`。依赖只在 `package.json` 或 `package-lock.json` 变化时重装。
- `make all`：前端完成后运行 Go 检查、race 测试并构建。
- `make build` / `make run` / `make dev`：重建 `frontend/dist`（不跑前端检查），再构建/运行。
- `npm --prefix frontend test`：已安装依赖时单独验证前端行为。组件测试在 `frontend/build/component-tests` 生成临时 SSR 产物，不监听端口；点击、加载这类交互在 `tests/components/interaction.test.mjs` 里用 happy-dom 挂载组件测试，产物在 `frontend/build/interaction-tests`。

坑：应用内置的签名 Node 可能无法加载 Rollup 原生模块，改用普通 Node 发行版（调整 PATH），不修改签名或系统安全设置。
