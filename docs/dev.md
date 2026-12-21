# 本地开发

开发命令与隔离；测试工具与规则检查的理由。

- 开发命令用 `CHANNEL=dev` 编译的 `asx-dev`，产物在 `bin/dev/`，只用开发库 `~/.asx-dev/`，与生产库读同一份 agent 数据，只读；进程与路径见 [architecture.md](architecture.md#进程)。
- 假数据只在测试的临时目录里，`make stack-test` 结束时删除。
- 构建需要 Go（见 `go.mod`）、Node 和 GNU Make。macOS 还需要 Xcode 命令行工具（Wails 需 cgo）；最低 macOS 版本是 Makefile 的 `MACOS_MIN`，取 12 是因为 Tailscale 依赖的 `certstore` 调用了 macOS 12 的 API。Windows 需要 WebView2 Runtime，使用 Git Bash 或 Cygwin 的 Make 与 shell；构建不需要 cgo，竞态测试需要对应架构的 MinGW-w64 GCC（可通过 `CC` 指定）。Linux 只构建 CLI（`CGO_ENABLED=0` 静态链接，`cmd/asx-app` 限定 macOS 与 Windows），竞态测试需要 GCC。
- 临时签名每次构建都变：选在“文稿”“桌面”等受保护目录下的项目，重装后系统可能再次询问访问权限。

## 命令

| 命令 | 作用 |
|---|---|
| `make dev` | 编译并启动 `asx-dev` 桌面应用 |
| `make dev-cli` | 编译 `bin/dev/asx-dev`；`asx` 始终指已安装的正式版 |
| `make dev-shell` | 同上，再进入 `PATH` 里有 `asx-dev` 的子 shell |
| `make dev-asx ARGS="..." [RUNNER="/usr/bin/time -l"]` | 跑一条 `asx-dev` 命令 |
| `make app` | macOS 组装 `bin/app.noindex/asx.app`（`.noindex` 让 Spotlight 不收录这份构建产物）：arm64 与 x86_64 合并，`asx` 放在 `Contents/MacOS` 供 App 链接，临时签名（ad-hoc），未公证；Windows 生成 `bin/release/asx-<版本>-windows-<架构>.zip` 与 SHA-256，内含 `asx.exe` 和 `asx-app.exe`。`scripts/licenses.sh` 生成依赖许可文本，缺一份就失败 |
| `make cli-package [VERSION=…]` | 仅 Linux：生成 `bin/release/asx-<版本>-linux-<架构>.tar.gz` 与 SHA-256，内含 `asx`、`SKILL.md` 与许可文本；`GOARCH=arm64 make cli-package` 交叉编译另一架构 |
| `make dmg [VERSION=0.1.2]` | 把 `asx.app` 打成 `bin/release/asx-<版本>.dmg` 并附 SHA-256，见[发布](#发布) |
| `make icon` | macOS 由 `scripts/icon-mask.png`（松鼠剪影蒙版，白为填充）经 `scripts/icon.swift` 重画各尺寸，再用 `iconutil` 生成提交在库里的 `scripts/asx.icns`，并生成菜单栏模板图标 `cmd/asx-app/tray.png`（黑色加透明，系统按浅色或深色菜单栏着色）。Windows 由 `scripts/icon-windows.py` 从同一 icns 提取图标，需 Python、LLVM 的 `llvm-rc` 与 `llvm-objcopy`、Visual Studio 的 `cvtres`，生成两个架构的 Windows 图标资源与托盘 PNG。构建直接使用仓库内的图标产物，无需这些生成工具 |
| `make install-app` / `make uninstall-app` | 把 `asx.app` 装到 `~/Applications` 或移除；App 运行时拒绝；移除时只删指向它的 `~/.local/bin/asx` 链接 |
| `make install` / `make uninstall` | 见 [client.md](client.md#安装) |
| `make dev-census` | 统计全部来源（不限项目）的记录类型，OpenCode 读库快照；`unknown`（含未声明的枚举值）要清零，`gaps` 是已知缺口 |
| `make dev-check` | 同样的统计当检查用：有未声明的类型或值、解不开的记录、装了却找不到会话、版本高于核实版本时逐条列出并失败；agent 更新后跑，读全部会话，按文件并行 |
| `make dev-audit [AGENT="kimi deepseek"]` | 按原始文件独立重算开发库里的会话并对比，见[对账](#对账)；需要 `zstd` 命令 |
| `make dev-claude-audit MODE=...` | `before`/`verify`：采集前后核对 Claude 文件未变，基线存在 `bin/dev/`，不放进数据目录；`duplicates`：[同名文件](agents/claudecode.md) |
| `make dev-opencode-audit` | 表结构与格式核对；只开库副本，像凭据的表只列名字 |
| `make stack-test` | 假数据 → CLI 选项目并采集 → 查询 → 第二个写入进程被拒；Windows 用 PowerShell 验证盘符目录与进程异常退出后重新采集 |
| `go test ./internal/provider/<agent> -update` | 重写 golden |

- 核对命令只读，只输出类型名、计数或布尔值，不输出路径、ID、正文；实现见 `cmd/asx-census`、`scripts/`。
- 冷启动验证：用只含所需 agent 目录只读别名的独立主目录，设 `ASX_AGENT_HOME`、`ASX_DATA_DIR`（`~/.asx-dev/` 下子目录）运行 `bin/asx`；不改写已有库的内部表来强制重采。

## 对账

`dev-check` 查出没见过的类型，对账查出见过但采错、采漏的内容。实现在 `scripts/audit/`，每个 agent 一个文件，另用 Python 读一遍原始文件，不共用 Go 解析器；有不一致就失败。只比对采集后没变过的来源，其余只计数。

| agent | 比对 | 独立依据 |
|---|---|---|
| Codex | 轮次、输入、回复、工具调用、用量 | 用量对照 Codex 自己写的累计值，回复对照 `response_item` 里的副本 |
| Claude Code | 父会话、输入与附件数、每次响应的用量、响应回答哪条输入 | 归属沿 `parentUuid` 回溯，不用 asx 的查找表 |
| Kimi | 轮次、输入、回复、推理、工具调用与成败、用量 | 输入取发给模型的副本 `context.append_message`，用量取 `usage.record` |
| DeepSeek Harness | 轮次、输入、回复、推理、工具调用与成败、每次响应的用量 | 工具调用取助手消息里的副本 |
| Antigravity | 父会话、输入、回复、推理、工具调用与成败、每次响应的用量 | 成败与用量取会话库 `conversations/<会话ID>.db` 的副本 |
| Grok Build | 父会话、输入、回复、工具名 | 没有：记录里每项只有一份，只能防改动带来的错误，查不出对格式的误解 |

OpenCode 没有对账：它存在会原地改写的库里，要先按采集时的快照比对；格式变化由 `make dev-opencode-audit` 与 `make dev-check` 查。

## CI

`.github/workflows/ci.yml` 在 macOS、Windows 与 Linux 上对推送到 `main` 和每个 PR 跑 `make all`、`make stack-test`、`govulncheck`。
- 私有词表不在 CI 上，个人信息检查在 CI 只查路径与邮箱。
- `go.mod` 的 `go` 行写到最新补丁版本，因为 `govulncheck` 按构建所用的标准库报漏洞；低于它的 Go 会自动下载该版本。`govulncheck` 报标准库漏洞时，提高这一行。
- Action 按提交哈希锁定，防止标签被改指；`.github/dependabot.yml` 每周提示升级。Go 与 npm 依赖只收 Dependabot 安全更新。

## 发布

推送 `v*` 标签后，`.github/workflows/release.yml` 在 macOS、Windows 与 Linux 分别跑 `make all`、`make stack-test`，由 macOS 执行 `make dmg`、Windows 执行 `make app`、Linux 执行 amd64 与 arm64 的 `make cli-package`；全部成功后把三个平台的安装包、校验值与填好仓库和版本的安装脚本（[安装脚本](client.md#安装脚本)）存成同一个 GitHub 发布草稿；人工看过再公开。一键安装取最新正式发布，所以公开时不要勾“预发布”，否则一键命令仍装上一个正式版本。版本号取自标签，构建时写入 `config.version` 供 `asx --version` 与 App 的“关于”显示；本机构建用 Makefile 的 `VERSION` 默认值。发布说明先列上一个 `v*` 标签以来的提交标题，再接 `.github/release-notes.md` 的安装说明；公开前可在草稿里改写。

- 只发 CI 打的包：内容与标签对得上，且打包前跑过全部测试。`make app` 用 `-trimpath`，本机路径不进二进制。
- 未公证：需要付费的苹果开发者账号。用户首次打开要在系统设置里放行；有账号后在 `make app` 换成正式签名，并在发布流程里加公证。
- Intel 版由 arm64 机器交叉编译，没有在 Intel 机器上运行过。

## 测试工具

`internal/testkit` 只供测试导入：

- `Gate`：让调用方停在已知位置，代替 sleep；等待有期限。
- `Snapshots`：代替 `internal/snapshot`，把库复制到测试临时目录，给读 SQLite 的 provider 用。
- 假 provider：读 `<home>/.fake/*.log`，一文件一会话、一行一轮次，`!` 开头为坏记录。
- store 包装：让 `Apply` 停住或失败；`SetParkAfter(n)` 给出确定的“部分已提交”时刻。
- `TempStore(t)`：临时 SQLite 库，测试与 `providertest` 共用。

## 代码规则检查

`internal/archtest` 的检查清单见 `AGENTS.md`，豁免以源码为准。不显然的理由：

- agent 数据只读也禁止运行程序：agent 的 CLI 会改自身状态。
- 只读检查是 `os` 标识符白名单加禁止名单；Windows 与 Linux 的原生调用（`x/sys/windows`、`x/sys/unix`，以及 `os.NewFile`）只向各自的目录监听文件开放必要的监听操作；`Truncate` 不禁（`time.Time` 同名，只读文件上本就失败），`Chmod`、`Chown` 禁（只读描述符上也能成功）；`providertest` 不链接进 App，豁免。
- 无注释的例外：编译指令、cgo 前导、移植版权行、`/* @vite-ignore */`。
- 无中文只豁免根下 `frontend/dist`、`docs`、`i18n`；测试里写成转义。
- 私有词放 `.git/info/asx-private-terms`（每行一个），词本身不进仓库。

## Desktop 前端工程

需要 Node >=22.18 与 npm（测试靠 Node 类型擦除，类型检查用 TypeScript）。首次构建装锁定依赖；App 不用远程资源。

| 命令 | 作用 |
|---|---|
| `make frontend` | 锁文件安装（仅锁文件变化时）→ 类型检查 → 测试 → 重建 `frontend/dist` |
| `make build` / `make run` / `make dev` | 只重建 `frontend/dist`，不跑前端检查 |
| `npm --prefix frontend test` | 单独跑前端测试，不监听端口 |

坑：应用内置的签名 Node 可能加载不了 Rollup 原生模块，改用普通 Node，不改签名。
