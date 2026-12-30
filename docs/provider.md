# Provider

provider 把一个来源单元翻译成统一模型（[store.md](store.md#最小单元)）：声明来源位置、解码原始记录、翻译成记录器调用；组装只在 `assemble.Recorder` 里。签名以 `internal/provider/provider.go` 为准；各 agent 格式见（[Claude Code](agents/claudecode.md)、[Codex](agents/codex.md)、[OpenCode](agents/opencode.md)、[Grok Build](agents/grokbuild.md)、[Kimi](agents/kimi.md)、[DeepSeek Harness](agents/deepseek.md)、[Antigravity](agents/antigravity.md)、[Pi](agents/pi.md)）。

## 接口

所有方法只读：不写 agent 数据，不调用 agent 程序，不读环境变量。

| 方法 | 语义 |
|---|---|
| `Info` | agent 标识、展示名、解析器版本、采集覆盖、技能目录；不能 panic |
| `Detect` | 是否安装与版本；没装不是错误 |
| `Inventory` | 全部单元（按 ref 排序）与监听根 |
| `Stat` | 单个单元现状；消失返回 `fs.ErrNotExist` |
| `Route` | 事件路径 → 单元，确定不了报 `Rescan`；不能 panic |
| `Identify` | 归属：会话键 + 工作目录或父会话至少一个（`SourceProject.Check`）；不确定返回 `ErrProjectUnknown`，暂时读不了则原样返回错误，由采集重试 |
| `Parse` | 一批行与新 cursor；错误 = 暂时不可读，`ErrBroken` = 来源变化前不再重试；坏记录只记诊断 |

| 模式 | 来源 | `Parse` |
|---|---|---|
| `Incremental` | 只追加的文件 | 从 cursor 续读；`More` = 还有，cursor 必须前进；`Reset` = cursor 作废 |
| `Replace` | 原地修改的会话（数据库行） | 整读，整体替换 |
| `Annotation` | 跨会话小索引（标题） | 整读，只含标题与诊断，从不删除 |

- 文件型一个文件一个单元；数据库型一个会话一个单元（`Ref.Unit` 为会话 ID）。一个会话单元只产出一个会话。
- 单元读到的每个文件都进入指纹与路由；agent 保存的附件副本除外（写入后不变）。
- 解析器版本保持初始值 1（`TestProvidersHaveDistinctAgentsDisplayNamesAndTheInitialParserVersion`）；解析语义或 cursor 结构变化时删库重建。
- 归属与解析走同一条翻译路径；超限或缺失即未知，从不退回全部项目。

## 记录器

provider 只调用记录器，不构造模型行（`TestProvidersBuildModelRowsOnlyThroughTheRecorder`）；记录器状态随 provider 状态存进 cursor，不含正文。

| 方法 | 规则 |
|---|---|
| `SetCwd`、`SetParent` | 先到为准；`SetCwd` 冲突返回 false，provider 记 `identity_conflict` |
| `SetBranch`、`SetRepo`、`SetVersion`、`Describe`、`SetKey` | 后到为准；已有内容后改键 panic |
| `Settle` | 归属已确定，`Identify` 停止 |
| `Ensure`、`Begin` | 按原生 ID / 序号开轮次，一直可写 |
| `Next`、`Open` | 顺序开轮次，上一轮未结束记 `unknown` 且不再可写 |
| `Finish` | `open` → `unknown` → 终态，终态先到为准 |
| `Add`、`Replace`、`ToolCall`、`ToolResult` | 条目；结果按原生调用 ID 配对，一个调用至多一个结果 |
| `Usage`、`Attacher`、`Title`、`Diagnose`、`Unknown` | 用量按响应 Key 覆盖；`Unknown` 每批每种一次 |

- 写入不可写的轮次 panic，保护层转为 `ErrBroken`。
- 有内容或元数据变化时才写出会话行；起止时间取传入的全部时间。

## 文件型

provider 嵌入 `filesource.Layout`，只声明路径规则、每种来源的模式与解析器（`linefile.NewSource` 或 `filesource.WholeFile`），其余方法由 `Layout` 实现。解析器是状态机 `linefile.Machine`：

| 方法 | 职责 |
|---|---|
| `Start` | 无 cursor 时建状态（内嵌 `linefile.Recording`） |
| `Resume` | 检查 provider 自己的状态是否自洽 |
| `Decode` | 行 → 原始记录 + 类型 |
| `Translate` | 记录 → 记录器调用；回读更早的行用 `Location.LineAt` |

- **续读位置**：最后一个完整行后的偏移 + 文件前缀 sha256；压缩文件经 `Decoder` 重放到偏移。
- **cursor 外壳**：校验和 + 状态结构指纹；任一不符即 `Reset`。
- **归属探测**：`linefile.Identify` 在前 64 条记录、1 MiB 内跑同一路径，`Settle` 即停。

## 附件

| 来源 | 处理 |
|---|---|
| 会话内联（base64） | 解码，挂在出现它的条目上 |
| agent 保存的副本 | `filesource.ReadAttachment` 只在 provider 自己的数据目录内读 |
| 本机其他文件 | 不读内容，记绝对路径（`assemble.Reference`） |

- 读不到不中断解析，只记诊断（[质量保障](#质量保障)）。
- 已知限制：副本不进指纹，副本晚于引用写入时图片要到下次重建才出现；真实数据里未见过，所以不改。

## 质量保障

- **记录目录**（`linefile.Counted`；文件型由 `filesource.Layout` 实现，按文件并行统计）：每种记录类型声明为三者之一，没声明的报 `unknown_record`。未知必须清零，缺口可以留着。
  - `Handled`：采集，必须有样例且确实影响结果。
  - `Ignored`：无需采集，原因写在 agent 文档里（`TestCatalogIgnoredKindsAreExplainedInTheAgentDoc`）。
  - `Gap`：有内容但未采集，不报诊断，`make dev-census` 计数；agent 文档的缺口表逐项写缺什么、为什么没做、怎么补，与目录双向一致（`TestCatalogGapsAreExactlyTheGapRowsOfTheAgentDoc`）。
- **类型逐个登记**：目录没有通配符，通配会藏住新类型。
- **枚举值**（`Catalog.Enums`）：解析依赖的状态、原因字段按“类型 → 字段路径 → 认识的值”声明，公共层对其他值报 `unknown_record`；契约测试把样例改成未声明的值，确认会报出来。路径经过数组时检查每个元素（如 `message.content.type`）。只声明解析器处理得对的值；采不到的内容块不声明，让它继续报出来。字段缺失公共层不报（很多字段本来可选）；结束原因、工具状态这类必有的字段，由解析器用 `linefile.MissingValue` 报。
- **核实版本**（`Info.Verified`）：格式核对过的最高版本，取会话数据自己记的那个（程序版本或日志格式版本，`Catalog.Version` 指出字段），agent 文档写同一个值（`TestVerifiedVersionsAreStatedInTheAgentDoc`）；格式里没有版本的留空。只用于 `make dev-check` 与 `asx status` 的提示，不影响采集。
- **agent 更新后**：跑 `make dev-check`。未声明的类型或值按来源归类；只是版本变高的，看更新说明或源码差异，没有影响就调高核实版本。
- **采集覆盖**：每个可选字段声明 `Captured`、`Absent`（格式里没有）或 `Missing`（未采集），后两者在 agent 文档里点名；汇总见 [coverage.md](../internal/provider/all/testdata/coverage.md)。
- **契约**：`providertest.Suite` = `RunFile`（清单、路由、续读、重置、只读、归属一致、每批 `model.Batch.Check`）+ golden + 覆盖 + 记录目录消融。

| 诊断 | 何时 |
|---|---|
| `bad_record` | 行不能解码或翻译出错 |
| `unknown_record` | 类型或枚举值不在记录目录里，键 `kind:<类型>` 或 `kind:<类型>#<字段>=<值>`；不像标识符的值只记 `(unprintable)` |
| `bad_attachment` | 其余附件或另存输出读不了、与摘要不符 |
| `unsupported_attachment` | 读附件的错误满足 `errors.ErrUnsupported`：来源是 URL、相对路径或会话目录之外 |
| `identity_conflict` | 身份字段互相矛盾 |

## 新增 agent

1. 建 `internal/provider/<agent>/`，按 [architecture.md](architecture.md#provider-包内文件) 放文件。
2. 实现路径规则、`Decode`、`Translate`、记录目录、采集覆盖。
3. 放脱敏样例（格式里的特殊情况也写进样例），跑 `providertest.Suite`，`-update` 生成 golden。
4. 在 `provider/all` 登记，`go test ./internal/provider/all -update`。
5. 写 `docs/agents/<agent>.md`，章节同现有各篇：来源与身份、解析要点、记录目录、采集覆盖。
6. 有公开源码的，从类型定义列全会落盘的类型与枚举值，文档“格式依据”写明版本；没有的写明靠什么核实。
7. 声明核实版本，`make dev-check` 通过。
