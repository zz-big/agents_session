# 命令行：会话读取、跨机查询、skill、安装与卸载

`asx` 让任意 agent 读到统一模型的旧会话（定位见 [README.md](README.md#解决什么)）。参数、输出与帮助以 `cmd/asx`、`--help` 与命令 golden 为准；本文只记约束与语义。

## 约束

- agent 数据只读；查询命令只读打开库、不拿写锁，可与 App 或 `capture --watch` 并行。
- 只写 asx 数据目录：`projects add/remove`、`capture` 写派生库与项目设置，`remote` 子命令见 [remote.md](remote.md)。
- 不联网（[远程查询](remote.md)除外）、不调用模型；输出原文，库与参数相同则逐字节相同。
- agent 经自己的 shell 主动调用；asx 不改 CLAUDE.md、AGENTS.md。

## 命令行行为

- 命令：`projects`、`capture`、`list`、`search`、`read`、`stats`、`export`、`status`、`remote`。退出码 0 成功，1 运行失败，2 用法错误。
- `--version` 输出名字与[构建时写入的版本](dev.md#发布)，不读库；没经 Makefile 构建的写 `unknown`。
- `list`、`latest` 默认只含主会话；`search`、`stats` 含子 agent。
- 未知字段输出 `unknown/null`；`stats` 分开已知小计与未知轮次数。格式见 [read.md](read.md#输出格式)。
- `export` 流式输出：首次读取失败无输出，中途失败可能留下半份文档，看退出码。
- 库缺失时查询命令返回 1 且不建库；`status` 遇库或项目设置异常仍报告其余部分并返回 0。
- `status` 每个 agent 一行：`ok`、`not installed`，或问题汇总（未知类型数、其他诊断数、读不了的来源数、版本高于[核实版本](provider.md#质量保障)）；库读不了时只写 `installed`。同一类型出现在多个文件里只算一种。
  - `--details` 再列版本（会话里采到的，没有写 `unknown`）与核实版本、数据目录、采集能力、每种未知类型、来源错误与诊断；`--json` 总是全部字段，汇总在每个 agent 的 `health`，库读不了时为 `null`。
  - 只反映已选项目；版本取最近 100 个会话里最高的。Kimi、DeepSeek 与 Pi 的日志格式版本不入库，版本变化只有 `make dev-check` 报，要在这里显示需给会话加一列。已知缺口不显示。

### 找到会话

- 引用 `agent/ID`、`latest`、`latest~N`；过滤参数只用于解析 `latest`，同一命令共用一次列表查询。在 agent 内 `latest` 通常是当前会话。
- `--here`：启动路径匹配当前目录及子目录，大小写规则同 `CwdUnder`（Windows 不区分），不含其他 worktree。
- `--repo`：接受远程 URL 或 `host/path`，与入库的仓库 ID 同样规整。

### 采集

项目范围见 [capture.md](capture.md#项目范围)。

- `asx projects` 只读、不建库；无法归属的来源只计数，明细在 `--json` 的 `issues`。
- `projects add/remove`、`capture` 要写锁，与 App 或另一个 `capture` 互斥，直接报错不排队。
- `capture` 首次对账排空后退出，`--watch` 持续监听；无已选项目时报错。

## `asx read`

给新会话“之前要做什么、得出了什么”，不是过程。

- 默认：每轮用户输入（已排除注入）与最后一条助手消息；附件只列一行；未结束或中断标明状态。
- 展开：`--replies all`、`--tools`（只摘要）、`--turn N --full`（不受字节限制）。
- 体积：单条 4 KiB，每会话 32 KiB（计费成本，见 `Options.SessionBytes`）；从最后一轮反向读满即停，超出时给出 `--before N` 读更早一窗的命令；`--before` 不能与 `--turn` 同用。
- 一致性：整窗读完才输出，逐会话刷新，失败即停。不是事务快照：采集中读到的是各页提交时的数据（[read.md](read.md#分页与一致性)）；要发现读取中途的变化得在库里给会话加版本号。

## 脱敏

- `read`、`search` 摘要默认脱敏，`--raw` 关闭；用法错误始终脱敏。规则见 [privacy.md](privacy.md)。
- `read` 先脱敏再截断，并隐藏敏感会话 ID 的展开命令；`search` 摘要先截取再脱敏，边缘凭据可能漏掉。

## 查询别的机器

被查询端见 [remote.md](remote.md)。

- 查询默认只查本机。`asx remote add <host>` 试查成功后加入电脑名单（与 App 共用 `machines.json`），`asx remote remove <host>` 移除；`asx remote` 列出名单并并发测连通。
- `--machine <host>` 让 `list`、`search`、`read`、`stats`、`export` 这一条查那台（不必在名单里）；`status`、`projects`、`capture` 始终本机。
- 一条命令只查一台电脑：不合并多台的结果，`agent/ID` 在本机找不到时也不去别的电脑找，要查别的电脑就指定 `--machine`。
- 查别的电脑时 `--here` 报错，改用 `--repo`：路径在对方不对应。输出与本地相同（[read.md](read.md#门面)）。

## skill

- `skills/asx/SKILL.md` 告诉 agent 何时、如何调用 `asx`，CLI 行为变化时同步修改；安装见[安装](#安装)。

## 安装

只有 `internal/install`（App 中点击）与 `make install`/`make uninstall` 写技能目录和 `~/.local/bin` 里与自己同名的项（`TestOnlyProvidersDeclareSkillFoldersAndOnlyTheInstallPackageNamesThemOtherwise`）。

- 名字是 `asx`，开发版是 `asx-dev`（[architecture.md](architecture.md#进程)）：两版可同时装，互不识别、更新或移除。`make install` 只装正式版，开发版 skill 从它自己的设置页装。
- skill 只有一份源文件，安装开发版时由 `skills.For` 把命令换成 `asx-dev`，并把说明改成只在用户点名 `asx-dev` 时使用，否则两版都装时 agent 会选错。
- 技能目录由 `provider.Info.SkillDir` 声明（相对 agent home）；同一目录的 agent 共享一份安装，设置页每行显示路径。已开着的 agent 会话可能要新开一个才看到新 skill。

| agent | 技能目录 |
|---|---|
| Claude Code | `.claude/skills` |
| OpenCode | `.config/opencode/skills` |
| Kimi | [桌面数据根](agents/kimi.md#来源与身份)下的 `daimon-share/daimon/skills`：桌面版启动内核时显式传入它，内核因此不读 `~/.agents/skills` |
| Antigravity | `.gemini/config/skills`：自带技能的说明写的全局目录，未核实是否触发 |
| Pi | `.pi/agent/skills` |
| Codex、Grok Build、DeepSeek Harness | `.agents/skills`；后两者是否读取未核实，核实办法是装好后确认能触发 asx skill |

- 设置页“Agent 集成”顶部显示采集状态，与 `asx status` 同一份汇总（`service.Health`）：都正常只有一行，否则只列有问题的 agent；明细看 `asx status --details`。
- 状态：无为未安装；与内嵌相同为已安装；`name:` 为自己的名字但内容不同为有新版本；指向另一已声明目录的软链接按目标判断；其余不是 asx 写的，报错不动。
- macOS App 启动时若 `~/.local/bin/<名字>` 不存在就链接到同目录的同名命令。已有的链接若指向某个 `.app` 包内的同名命令而目标已不存在（App 换了位置或被删），就改指自己，卸载时也移除；其余已存在的不动，包括指向另一份仍在的 App。装 skill 前先确保命令存在。
- Windows App 把自带的 `<名字>.exe` 复制到 `~/.local/bin/<名字>.exe`。不用批处理启动脚本，是因为 cmd 会把转发的参数再解析一遍，`&`、`|`、`^` 会拆开命令；不用符号链接，是因为它要开发者模式或管理员权限。内容与自带的一致算已安装；是同一 Go 模块（`debug/buildinfo` 的主模块路径）构建的其他版本算过期，启动时替换；其他程序保留不动。副本不随 App 更新，所以装了新版本后要打开一次 App 才会刷新；有多个 App 副本时，最后打开的那个决定这份命令的版本。命令正在运行时替换会失败并报错。需要将该目录加入用户 `PATH`；便携目录里的 `.exe` 也可直接执行。
- App 在只读卷上运行时不建链接，也不能装 skill：从安装镜像直接打开，或 macOS 把刚下载的 App 放到临时位置运行，都是只读卷，推出后链接会失效。移到“应用程序”重新打开即可。
- macOS 的 `make install` 复制 CLI，写 `~/.agents/skills/asx` 并从 `~/.claude/skills/asx` 软链接（那里已有别的东西时报错停止，`make uninstall` 只删指向 asx skill 的链接）；用正式库 `~/.asx/`。Linux 同样用 `make install`，或用发布附带的 `install.sh`（见[安装脚本](#安装脚本)），或从发布包手动放置命令与 `SKILL.md`；Linux 没有桌面应用，不自动建命令链接。Windows 通过桌面应用安装与卸载命令及 skill。

### 安装脚本

发布附带 `install.sh`（macOS、Linux）与 `install.ps1`（Windows），由 `scripts/` 下的同名脚本在发版时填入仓库与版本号生成，所以只装生成它的那个版本；README 的一键命令取最新正式发布（`releases/latest`，不含草稿与预发布）里的脚本。

- 都先下载对应文件与 `.sha256` 并校验，不符就停止；`ASX_DOWNLOAD`、`ASX_VERSION` 可改下载地址与版本，用于测试。
- macOS：挂载 dmg 后复制 `asx.app`。目标依次是 `ASX_APP_DIR`、仅 `/Applications` 有旧副本时的 `/Applications`、`~/Applications`；那份 App 在运行时拒绝。装完按 App 启动时的同一规则建 `~/.local/bin/asx` 链接（见上），所以不打开 App 也能用命令；skill 仍在设置页里装。curl 下载不带隔离属性，这样装的 App 首次打开不经 Gatekeeper 拦截。
- Linux：按 `uname -m` 取 amd64 或 arm64 包，`asx` 先写临时文件再改名替换（运行中的 `capture --watch` 不受影响），`SKILL.md` 写入 `~/.agents/skills/asx`；`~/.claude` 存在时建 `~/.claude/skills/asx` 链接；那里已有不指向 asx skill 的文件、目录或链接时不动并提示。
- Windows：先解压到临时目录，再把 `%LOCALAPPDATA%\Programs\asx` 整个换掉（旧目录先改名，有文件被占用就改名失败、原样保留，不会新旧混装）；该目录里的 `asx-app` 或 `asx` 在运行时直接拒绝。建开始菜单快捷方式，把 `~/.local/bin` 加入用户 `PATH`：按注册表原值读写（保留 `%USERPROFILE%` 这类未展开的条目与 `REG_EXPAND_SZ` 类型），再广播环境变更让新开的终端生效。`asx.exe` 由 App 打开时复制到那里，所以装完或更新后要先打开一次 App，`asx` 命令才是新版本。

## 卸载

设置页“通用”底部的“卸载”调用 `Desktop.Uninstall`，供没有源码的人用；源码安装的命令用 `make uninstall` 移除。

1. 注销[远程节点](remote.md#被查询的机器)，最多等 30 秒。失败时什么都不移除，由用户选重试或跳过；跳过后要自己到 Tailscale 后台删除设备。
2. 移除各 agent 的 skill 和[自己的命令链接](#安装)。不是 asx 写的、以及 `make install` 复制的命令都不动，确认框里列出路径。
3. 勾选“同时删除会话库和设置”时（默认不勾）：停止采集、关库，仍持有写锁时删除 DataDir 里 asx 自己的文件。按文件名删，`ASX_DATA_DIR` 指向的目录里有别的文件就保留它们和目录。
4. 把 App 移到废纸篓并退出，不直接删除，用户还能放回。移不动时不退出，提示重试或手动移动；从只读卷运行或不是 `.app` 包时没有可移的，直接退出。放回后重新打开会再建命令链接。

- Windows 的应用是便携可执行文件，退出后用户可移除应用目录，以及安装脚本建的开始菜单快捷方式；安装脚本加进用户 `PATH` 的 `~/.local/bin` 保留，别的工具也可能在用；运行中无法可靠移动自己的可执行文件。删除数据时保留用于互斥的空锁文件以及 WebView2 正在使用的界面缓存。

- 前面的步骤失败就不做后面的，重试是安全的；移不动 App 后的重试不再注销节点。
- 只剩 asx 副本的会话（原始文件已删）随数据删除后无法恢复，确认框不提示：这种情况少见，写出来容易让人误以为会删 agent 的会话。
- `~/Library` 下 `Caches`、`WebKit`、`Preferences` 里以 bundle ID（`local.asx.desktop`）或可执行文件名命名的项不清理：App 运行时 WebKit 还在用，要清得另起一个等 App 退出后运行的进程。里面只有界面偏好与缓存，可手动删除。
