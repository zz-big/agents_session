# 客户端：命令行、会话读取、MCP

M2 不做“跨 agent 转交”，而是给所有 agent 同一个**读取历史会话的能力**：新开一个会话，告诉它读某一个或几个旧会话，它自己通过 `asx` 读取本地库。不同 agent 读到的是同一份统一模型，跨 agent 因此成立，asx 不需要知道“交给谁、怎么交”。定位见 [overview.md](overview.md)。

## 约束

- **agent 数据只读。** `asx` 不运行 agent 程序，不改 agent 的文件与配置。查询命令只读打开本地库；只有 `projects add/remove` 与 `capture` 写派生库和项目设置，规则见下文“采集”。
- **不联网，不调用模型。** 读到的是存储的原文，按规则筛选和截断，不做模型总结；结果可复现。
- **由 agent 主动读取。** agent 用自己的 shell 工具运行 `asx`（无需配置即可用），或通过 MCP（用户自己在 agent 配置里添加）。若希望 agent 自动知道这个能力，由用户在 CLAUDE.md、AGENTS.md 里自己加一行说明；asx 只提供可粘贴的文字。

## 读什么

### 默认：每轮的用户输入与最终回复

新会话需要的是“之前要做什么、得出了什么”，不是过程。默认每一轮只输出：

- **用户输入**：存储时已排除注入内容（系统提醒、命令输出、工具结果）。
- **附件**：用户输入带的图片和文档在该条下面各列一行，如 `[image: image/png, 12.4 KB]`、`[document: notes.txt, text/plain, 2.0 KB, not stored]`，只有说明，不含内容；JSON 输出在条目的 `attachments` 中。
- **最终回复**：该轮最后一条助手消息。轮次未结束或被中断时，输出目前最后一条并标明状态；该轮没有助手消息时注明“无回复”。

默认不输出推理、工具调用、工具结果、中间回复和压缩记录。每个会话开头有一行来源：agent、会话 ID、标题、仓库、分支、工作目录、最后活动时间、轮次数。

### 按需展开

由 agent 自己决定是否需要：

| 选项 | 增加 |
|---|---|
| `--replies all` | 每轮全部助手消息 |
| `--tools` | 工具调用，每次一行：名称、参数摘要、成功 / 失败 / 未返回；最终回复保持在它原来的位置 |
| `--files` | 改动的文件；未实现，依赖下文“文件改动” |
| `--turn N --full` | 指定轮次的全部条目，含推理与工具结果 |

### 体积

- 单条文本上限 4 KiB，超出按字符截断，注明原长度和读全文的命令。
- 每个会话的总上限默认 32 KiB：优先保留最近的轮次，输出仍按时间正序；放不下的较早轮次省略，并注明省略了几轮、如何读取（`--turn`）。上限按与格式无关的计费成本计算（正文字节加每轮固定开销），实际输出含头部、标记和 JSON 语法，可能略超；定义以 `internal/readview` 的 `Options.SessionBytes` 为准。
- 上限可调；同一库内容与参数下输出逐字节相同。

## 找到会话

用户通常不记得会话 ID，所以引用方式要简单：

- `agent/ID`：单个参数，可从 `asx list`、`asx search` 的输出直接复制。
- `latest`：最近活动的一个主会话；`latest~N` 为它之前的第 N 个。默认不计子 agent 会话（`--subagents all` 或 `only` 才计入），配合其他筛选使用。在 agent 内部运行时，`latest` 通常就是这个 agent 自己正在进行的会话（App 实时采集），上一个会话是 `latest~1`。
- `--here`：只看工作目录在当前目录（或其子目录）下的会话，按启动时的绝对路径、大小写敏感匹配；同一仓库的其他 worktree 不算，整个仓库用 `--repo`。对 `list`、`search`、`stats`、`read`、`export` 都有效（`read`、`export` 只用它解析 `latest`）。
- 一次可读多个：`asx read <ref> <ref> ...`，每个会话各自受总上限约束。

例：`asx read latest~1 --here`、`asx read codex/<id> claudecode/<id> --tools`。

## 命令与 MCP

- **`asx read`**：人和 agent 共用的读取命令，按上文默认精简、默认脱敏、有总上限、支持多个会话；完整导出用 `asx export`，两者共用 `export.Walk` 的分页读取。
- **skill**：`skills/asx/SKILL.md` 告诉 agent 何时、如何调用 `asx`，格式为 Codex 与 Claude Code 共用的 `SKILL.md`。参数以 CLI 为准，CLI 行为变化时同步修改。`make install` 把 CLI 装到 `~/.local/bin/asx`，把 skill 装到 `~/.agents/skills/asx`（Codex 等读取），并从 `~/.claude/skills/asx` 建软链接（Claude Code 不读 `~/.agents`）；`make uninstall` 移除这三处。装好的 `asx` 使用正式库 `~/.asx/`，需要 App 或 `asx capture` 采集后 agent 才能读到会话。
- **`asx mcp`**（之后）：同一能力的薄包装。stdio 传输，由 agent 启动，不开端口，只读。工具：`list_sessions`、`search_sessions`、`read_sessions`（参数同 `asx read`），结果有上限并可分页；入参与输出字段有 golden 测试。MCP 依赖须宽松许可并写入依赖表。

## 脱敏

`asx read`、`asx search` 的摘要与 MCP 默认脱敏；用户明确需要原文时加 `--raw`。摘要按 `SnippetRunes` 截取后再脱敏，截断在窗口边缘的凭据可能不再匹配规则。为什么脱敏、匹配什么不匹配什么，见 [privacy.md](privacy.md)。

## 恢复会话

恢复命令尚未实现，也不附带在 `asx read` 输出中。届时由用户自己运行，asx 不执行。命令是 agent 专属事实，由各 provider 以纯函数提供（返回参数列表，从不执行），格式按官方文档核实后写进 [provider.md](provider.md)，不通过运行 agent 程序（包括 `--help`）获取。

## 文件改动（未实现）

`--files` 及会话详情需要文件改动事实：`model` 新增 `FileChange{Session, TurnSeq, ItemSeq, Path, Op}`，由 provider 在解析时从完整工具参数中得出（存储的参数摘要只有 512 字节），只记录工具调用声明的改动，不读文件系统；需更新 [store.md](store.md#建模规则)、storetest、两个 provider 的样例与 golden，并升 ParserVersion。默认读取已通过 `store.ItemQuery.Kinds` 跳过工具结果正文，`--here` 由 `store.SessionFilter.CwdUnder` 在 SQL 中完成。

## 命令行行为

命令：`projects`、`capture`、`list`、`search`、`read`、`stats`、`export`、`status`。首次使用：`asx projects add .`（或其他目录）→ `asx capture` → `asx list --here`。

`bin/asx`（不带命令）、`bin/asx --help` 及 `bin/asx <command> --help` 显示命令和参数，不要求数据库存在。各命令接受位置参数前后的选项，`--` 结束选项解析；`list/search/stats/read/export` 共用过滤参数与 `--here`。会话引用统一为 `agent/ID`、`latest` 或 `latest~N`（`read` 可多个，`export` 一个）；过滤参数只用于解析 `latest`。退出码：0 成功，1 运行失败，2 用法错误；错误写 stderr。`list/search` 的文本输出提供下一页命令，JSON 返回 `next`；`export` 自动读完条目页，只写 stdout，文件重定向由调用者负责。流式输出中途失败可能留下不完整文档，调用者需检查退出码。导出先读一次元数据，再按条目页流式输出，正文内存为一页（可能含一条超大条目）；未知会话、格式或首次读取错误不产生输出，写失败最迟在下一页边界停止读取。可移植 JSON 的字段名属于 `export`，`model` 与 `store` 类型只是存储契约。

`list` 与 `latest` 默认只含主会话，`--subagents all` 或 `only` 才显示子 agent 会话；`search`、`stats` 默认包含子 agent。

未知字段以 `unknown/null` 表示；`stats` 明确输出已知小计和未知轮次数，不把小计冒充完整用量。文本时间用本地时区，JSON 用 UTC。`status` 汇报已选项目、agent 探测、库（`database.bytes` 仅计算主数据库文件）、计数与最近的来源错误和诊断（每条诊断带分类 `code`，取值见[诊断分类](provider.md#诊断分类)）；即使数据库缺失、损坏或版本不匹配、项目设置损坏，它仍报告其余部分并返回 0。查询命令在库缺失时返回 1，不建库。

查询命令不获取写锁，可以与 App 或 `asx capture --watch` 同时查询已提交的 WAL 数据；跨页读取不是一致事务快照。需要静态导出时，先暂停采集并确认当前批次结束。查询命令不修改主数据库和应用文件，但 SQLite 只读连接可能创建或修改派生库自身的 `-wal/-shm` 协调文件；这不适用于 agent 源文件，后者始终只读。

### 采集

项目范围的语义见 [capture.md](capture.md#项目范围)，CLI 只是它的另一个入口：

- `asx projects` 列出已选项目及在其下发现会话的 agent（还没有会话时写 `no sessions yet`），只读，不拿写锁、不建库，App 运行时也可用。
- `asx projects add <dir>...` / `remove <dir>...` 修改范围。相对路径按当前目录转为绝对路径；任何目录都能添加（包括还没有会话的），它的子目录一并采集；移除未选的目录报错；移除只停止未来采集，保留历史。
- 文本输出：`asx projects`、`add`、`remove` 都只列已选项目。无法确定项目的来源只汇总为一行计数，明细在 `--json` 的 `issues`。
- `asx capture` 按已选范围采集，首次对账排空后退出并打印每个 agent 的来源数和错误数；没有已选项目时报错。`--watch` 之后持续监听，Ctrl-C 正常退出（返回 0）。
- 修改范围和采集需要数据目录写锁，与 App 或另一个 `asx capture` 互斥：此时报错并提示先退出 App，不排队、不通知 App。agent 也能运行这些命令；希望 agent 只读历史时，在给 agent 的说明里只写 `list`、`search`、`read`。

### `asx read` 细节

`asx read` 默认只展示每轮用户输入和最后一条助手回复，先脱敏，再按 UTF-8 字节截断。多个会话各自受预算限制；预算为正文加每轮固定成本，不是最终文件大小上限。恢复命令不属于此功能。

`--replies all` 展示中间回复；`--tools` 仅增加工具调用摘要，不读取工具结果正文。`--turn N --full` 读取该轮全部存储正文并绕过字节限制，仍默认脱敏；`--raw` 才关闭脱敏。用法错误始终脱敏，参数合法解析后才允许原样输出运行时错误。敏感会话 ID 的展开命令会隐藏，避免从截断标记泄露。

read 的过滤参数只用于解析 `latest` / `latest~N`，未给 `--subagents` 时只计主会话（在 agent 内运行时 `latest` 通常是当前会话本身，上一个是 `latest~1`），显式 `agent/ID` 引用直接读取；同一命令中的所有 `latest~N` 共用一次列表查询，解析期间新增会话不会让相对位置漂移；重复引用去重后保留输入顺序。

读取采用单遍整轮窗口：默认窗口读取完成后才开始输出该会话，检测到元数据变化时重试一次并标记 changed；完整轮次模式开始输出后不重试。读取不是事务快照：同元数据、同长度的正文替换可能未被察觉而混合新旧页，此限制由 `TestSameMetadataReplacementIsDocumentedLimit` 固定。窗口限制的是计费成本，不是进程内存硬上限。来源删除或输出失败可能使整个命令失败，已输出部分不能撤回。每个会话输出后刷新，失败后不读取下一个会话。脱敏是有限的格式启发式，不保证识别所有机密，规则见 [privacy.md](privacy.md)。

## 待定

1. MCP 依赖的选择。
2. 单条 4 KiB、单会话 32 KiB 两个默认上限是否需要按真实使用再调整。
