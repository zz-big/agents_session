# 客户端：命令行、会话读取、MCP

所有 agent 共用一个**读取历史会话的能力**：在新会话里让 agent 通过 `asx` 读某几个旧会话；各 agent 读到同一份统一模型，asx 不负责转交。定位见 [overview.md](overview.md)。参数、输出格式与帮助文字以 `cmd/asx` 的实现、`--help` 与命令 golden 为准；本文只记约束与语义。

## 约束

- **agent 数据只读。** `asx` 不运行 agent 程序，不改 agent 的文件与配置。查询命令只读打开本地库；只有 `projects add/remove` 与 `capture` 写派生库和项目设置。
- **不联网，不调用模型。** 输出存储的原文，按规则筛选和截断，不做模型总结；同一库内容与参数下输出逐字节相同。
- **由 agent 主动读取。** agent 用自己的 shell 运行 `asx`，或通过 MCP（用户自己在 agent 配置里添加）。asx 不改 CLAUDE.md、AGENTS.md，只提供可粘贴的说明。

## `asx read`

新会话需要的是“之前要做什么、得出了什么”，不是过程：

- 默认每轮只输出用户输入（存储时已排除注入内容）与最后一条助手消息；附件只列一行说明，不含内容。轮次未结束或中断时标明状态。
- 按需展开：`--replies all`（全部助手消息）、`--tools`（工具调用摘要，不读结果正文）、`--turn N --full`（该轮全部条目，绕过字节限制）。`--files` 未实现，见 [roadmap.md](roadmap.md#待定)。
- 体积：单条文本 4 KiB，每个会话 32 KiB，超出时保留最近的轮次，并给出用 `--before <最早保留的轮次>` 读取更早一窗的命令。窗口从最后一轮反向读取，预算满即停，读取量随输出而不是会话长度增长；`--before N` 让窗口止于第 N 轮之前，不能与 `--turn` 同用。上限按计费成本（正文字节加每轮固定开销）计算，不是输出文件大小或内存硬上限；定义以 `internal/readview` 的 `Options.SessionBytes` 为准。
- 先脱敏再截断。敏感会话 ID 的展开命令会隐藏，避免从截断标记泄露。用法错误始终脱敏。
- 读取是单遍整轮窗口：窗口读完才输出该会话，检测到元数据变化时重试一次并标记 changed；完整轮次模式开始输出后不重试。读取不是事务快照：同元数据、同长度的正文替换可能混合新旧页，由 `TestSameMetadataReplacementIsDocumentedLimit` 固定。
- 每个会话输出后刷新，失败后不读下一个；已输出的部分不能撤回。
- 完整导出用 `asx export`，两者共用 `export.Walk` 的分页读取。

## 找到会话

- 引用为 `agent/ID`、`latest` 或 `latest~N`；`read` 可多个，`export` 一个。过滤参数只用于解析 `latest`；同一命令中的所有 `latest~N` 共用一次列表查询，解析期间新增会话不会让相对位置漂移。
- `latest` 默认只计主会话。在 agent 内运行时 `latest` 通常就是当前会话（App 实时采集），上一个是 `latest~1`。
- `--here` 按启动时的绝对路径匹配当前目录及其子目录，区分大小写；同一仓库的其他 worktree 不算，整个仓库用 `--repo`。
- `--repo` 接受远程 URL（https、ssh、scp 写法）或 `host/path`，与入库的仓库 ID 同样规整：去掉协议、用户、`.git` 与首尾 `/`，不区分大小写。

## 命令与 MCP

- **skill**：`skills/asx/SKILL.md` 告诉 agent 何时、如何调用 `asx`，各 agent 共用同一格式；CLI 行为变化时同步修改。安装见[安装](#安装)。
- **`asx mcp`**（之后）：同一能力的薄包装，stdio、由 agent 启动、不开端口、只读；工具 `list_sessions`、`search_sessions`、`read_sessions`，结果有上限并可分页，入参与输出有 golden。

## 脱敏

`asx read`、`asx search` 的摘要与 MCP 默认脱敏，`--raw` 关闭。摘要先截取再脱敏，截断在窗口边缘的凭据可能不再匹配。规则见 [privacy.md](privacy.md)。

## 命令行行为

- 命令：`projects`、`capture`、`list`、`search`、`read`、`stats`、`export`、`status`。退出码：0 成功，1 运行失败，2 用法错误。
- `list` 与 `latest` 默认只含主会话；`search`、`stats` 默认包含子 agent。
- 未知字段输出 `unknown/null`；`stats` 分开输出已知小计与未知轮次数。文本时间用本地时区，JSON 用 UTC。可移植 JSON 的字段名属于 `export`，`model` 与 `store` 只是存储契约。
- `export` 先读元数据再按条目页流式输出，正文内存为一页；未知会话或首次读取错误不产生输出，中途失败可能留下不完整文档，调用者检查退出码。
- `status` 在数据库缺失、损坏或版本不匹配、项目设置损坏时仍报告其余部分并返回 0；查询命令在库缺失时返回 1，不建库。
- 查询命令不拿写锁，可与 App 或 `asx capture --watch` 同时读已提交数据；跨页读取不是事务快照，需要静态导出时先暂停采集。

### 采集

项目范围的语义见 [capture.md](capture.md#项目范围)，CLI 是它的另一个入口：

- `asx projects` 只读，不拿写锁、不建库，App 运行时也可用。无法确定项目的来源只汇总计数，明细在 `--json` 的 `issues`。
- `projects add/remove` 与 `capture` 需要数据目录写锁，与 App 或另一个 `asx capture` 互斥：报错并提示先退出 App，不排队、不通知 App。希望 agent 只读历史时，给 agent 的说明里只写 `list`、`search`、`read`。
- `asx capture` 首次对账排空后退出；`--watch` 持续监听，Ctrl-C 正常退出。没有已选项目时报错。

## 待定

1. MCP 依赖的选择。
2. 单条 4 KiB、单会话 32 KiB 两个默认上限是否需要按真实使用再调整。

## 安装

asx 只在两处写 agent 能看到的位置：各 agent 技能目录下的 `asx` 一项，和 `~/.local/bin/asx` 命令。写这两处的只有 `internal/install`（桌面应用）和 `make install`/`make uninstall`（用户自己运行），由 `TestOnlyProvidersDeclareSkillFoldersAndOnlyTheInstallPackageNamesThemOtherwise` 约束；其他 agent 文件仍然只读。

- **技能目录由 provider 声明**：`provider.Info.SkillDir`（相对 agent home，空表示不支持）。目前 Claude Code 为 `.claude/skills`，OpenCode 为 `.config/opencode/skills`，Kimi 为桌面版 daimon 的 `Library/Application Support/kimi-desktop/daimon-share/daimon/skills`（桌面版启动内核时显式传入这个目录，内核因此不再读 `~/.agents/skills`），Codex、Grok Build、DeepSeek Harness 共用 `.agents/skills`。Grok Build 与 DeepSeek Harness 是否读取 `.agents/skills` 尚未在它们的程序里核实，核实前装上可能不生效；核实的办法是在这些 agent 里装好后确认能触发 asx skill。已经开着的 agent 会话可能要新开一个会话才看到新装的 skill。
- **状态**：某 agent 的 `asx` 项不存在为未安装；只含与内嵌 skill 相同的 `SKILL.md` 为已安装；`SKILL.md` 以 `name: asx` 开头但内容不同为有新版本；`make install` 建的、指向另一个已声明技能目录下 `asx` 的软链接按目标内容判断；其余（别的文件、多余文件、指向别处的链接）都不是 asx 写的，安装与移除都报错，不改动。
- **共用目录**：声明同一目录的 agent 共享一份安装，给其中一个安装或移除就同时作用于其他几个；设置页每行显示安装路径，路径相同即共用。
- **命令**：桌面应用启动时，若 `~/.local/bin/asx` 不存在，就链接到与应用同目录的 `asx`（没有附带命令行的构建报 `ErrUnsupported` 并记日志）。已存在且不是这条链接时（例如 `make install` 复制的文件）不动它。安装 skill 前也先确保命令存在，因为 skill 依赖它；设置页因此不单独提供安装或移除命令，卸载用 `make uninstall`。
- **`make install`**：把 CLI 复制到 `~/.local/bin/asx`，skill 写到 `~/.agents/skills/asx`，并从 `~/.claude/skills/asx` 建软链接；`make uninstall` 移除这三处。装好的 `asx` 用正式库 `~/.asx/`。

