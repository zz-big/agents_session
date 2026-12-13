# Provider：接口与各 agent 格式

签名以 `internal/provider/provider.go` 为准，文件型的行为契约以 `providertest.RunFile` 为准。本文先写所有 provider 共同的语义，再记各 agent 的格式事实（来自本机只读抽样）；格式变化以各 provider 的测试样例为准。

## 接口语义

### 来源单元与模式

- 采集的单位是来源单元（`provider.Unit`）：`Ref`、模式、指纹、修改时间。
  - 文件型一个文件一个单元，`Ref.Unit` 为空；数据库型一个会话一个单元，`Path` 是库文件，`Unit` 是会话 ID。
  - 修改时间只用于补齐时最近修改优先；给不出时留零值，表示未知，排在最后，不影响正确性。
  - 指纹不透明，只比较是否相等，只用于发现变化；内容是否被重写由 `Parse` 判断。单元读到的每个文件都要进入它的指纹与路由，否则依赖的文件变了不会重读（例子见 [Kimi](#kimi) 的标题）。
- 模式决定怎么写入：

| 模式 | 来源 | 写入 |
|---|---|---|
| `Incremental` | 只追加的会话文件 | `Parse` 从 cursor 续读 |
| `Replace` | 会被原地修改或删除的会话（数据库行） | 每次整读，引擎整体替换该单元的数据，删除因此不需要墓碑 |
| `Annotation` | 跨会话的小索引（如 Codex 标题索引） | 每次整读，批次只含标题与诊断，引擎按项目范围过滤后覆盖写入，从不删除；整读比续读加范围变化后的回退重放简单 |

- `Replace` 与 `Annotation` 以空 cursor、不限大小调用 `Parse`，不设置 `More` 与 `Reset`。

### `provider.Provider` 的方法

- **只读**：不写 agent 数据，不调用 agent 程序。
- **`Info`**：取值固定：agent 标识、展示名、解析器版本、采集覆盖。`asx status` 的四个能力布尔值由覆盖推导（`turn.model`、`usage.tokens`、`session.branch`、`session.parent`）。
- **`Detect`**：读取记录里的版本，不调用 agent；没装不是错误，空安装也算已安装。
- **`Inventory`**：列出全部单元（按 ref 排序）与监听根，没装时为空。
- **`Stat`**：单个单元的现状；已消失时返回满足 `fs.ErrNotExist` 的错误。
- **`Route`**：把事件路径映射为单元；`Rescan` 表示无法从路径确定（如数据库文件），引擎随之对账。
- **`ParserVersion`**：解析语义变化（同样输入得到不同结果）时递增，引擎随之重建该 agent 的来源；cursor 状态的结构变化不需要递增（见下文 cursor 外壳）。
- **`Parse`**：
  - 返回错误表示暂时不可读，之后重试；来源本身不能解析时返回包装 `ErrBroken` 的错误，来源变化前不再重试。坏记录不是错误，记为诊断。
  - 对 `Incremental`：cursor 为 nil 从头读；`MaxBytes` 是每批软上限（至少一条记录，`<= 0` 不限）；`More` 表示还有完整记录，用 `Next` 继续，且要求 cursor 前进；`Reset` 表示 cursor 不再适用，单独出现。
  - 同一批次可以多次带同一主键的记录，最后一份必须是最终状态；不去重，由存储按顺序覆盖（[store.md](store.md)）。
  - 诊断的 `Source` 是被解析的单元，`Code` 取自[诊断分类](#诊断分类)。
- **保护层**：`provider/all` 给每个 provider 包一层保护，方法里的 panic 变成带 agent 与方法名的 `ErrBroken`。保护放在登记处而不是分散的调用点，免得漏掉一处。`Info` 与 `Route` 没有错误返回值，实现不能 panic。`Census` 按 agent 运行在同一保护下，记录目录与取类型函数里的 panic 也变成该 agent 的错误。

### 项目归属（`Identify`）

- 会话单元（`Incremental`、`Replace`）必须回答归属，归属未知的不采集；`Annotation` 单元没有归属。
- `SourceProject`：会话键非空且属于本 agent，工作目录（绝对路径）与父会话 ID 至少有一个。唯一的检查是 `SourceProject.Check`，`linefile.Identify`、`projects` 与契约测试都用它。
- 归属与解析出自同一份解释：文件型用 `linefile.Identify` 在有界前缀上运行解析状态机本身，数据库型用同一查询。超限或缺失保持未知（`ErrProjectUnknown`），从不退回到“全部项目”或无限制解析。

### 组装规则（`provider/assemble`）

- **时间**：RFC 3339 转 UTC 截到毫秒（`assemble.Time`），解析失败为未知；毫秒整数用 `assemble.Millis`，不大于 0 为未知。
- **正文**：工具调用与结果截断到 64 KiB（`ToolTextLimit`），其他完整保存；工具参数摘要截断到 512 字节（`ArgSummaryLimit`）。`Bytes` 是截断前长度加只计长度的隐藏内容（加密推理、`redacted_thinking`）。空正文只有用户消息留空串。
- **工具配对**：调用登记在所在轮次的 `assemble.Turn`，结果到达时写入 `ResultItemSeq`、`OK` 与可选耗时。
- **时间线**（`assemble.Timeline`，内嵌在 cursor 状态里）：
  - `Begin` 开新轮次并放宽会话开始时间；`Open` 在没有进行中的轮次时开一个起点未知的轮次。
  - `End` 设置终态与结束时间，先到的为准；`Close` 在新输入到来时把未结束的轮次记为给定状态，结束时间保持未知。
  - 每次推进最后活跃时间，并把会话最新状态放进批次。`Resumes` 检查续读的状态属于同一会话且轮次计数与当前轮次一致。
- 轮次如何划分、哪条记录成为哪种条目由各 provider 决定。

### 附件

- 会话文件里内联的内容（base64 图片、文档）解码后写入 `model.Attachment`，挂在出现它的条目上（`TurnSeq`、`ItemSeq`、`Index`）。缺媒体类型记 `application/octet-stream`。
- 只给出外部路径的附件不跟随读取：文件不归 asx 管，路径也可能已失效。
- 单个超过 5 MiB（`model.MaxAttachmentBytes`）只记类型、名称和大小，不存内容，防止少量大文件撑大库。
- 不能解码的记一条诊断，不中断解析。附件不进入搜索；`asx read` 与导出只输出一行引用说明。

### 文件型续读（`provider/linefile`）

适用于只追加、按行分隔的文件，只用 `os.Open`。

- **位置**：`Position` 是最后一个完整行之后的偏移，加文件前 `min(Offset, PrefixBytes)` 字节的 sha256，用来发现重写或截断（超出前缀的部分只能靠长度）。`Valid` 拒绝停在开头的非空 cursor。
- **读行**：`Read` 对每个完整行回调并给出偏移；没有换行的末行留到下次。读满 `maxBytes` 的那一行后停止，所以一批至少一行；行长度不限，回调不能保留行内容。到底时探测下一行是否完整以设置 `More`。
- **解码**：`Decoder` 把文件转成偏移所指的字节流（如 `linefile.Zstd`：单线程、窗口上限 128 MiB），续读时重放到偏移，不解压到磁盘。
- **cursor 外壳**：带校验和与状态结构指纹（由状态 Go 类型的导出字段名、JSON 标签与类型反射得出），任何结构变化都使旧 cursor 失效并重置，不靠手工版本号。只改字段含义属于语义变化，递增 `ParserVersion`。状态类型归 provider，内嵌 `linefile.Checkpoint`。
- **`linefile.Parse`** 驱动 `Machine`：
  - `Start` 给初始状态（来源不属于它时报错）；`Resume` 校验并恢复不进 cursor 的字段；`Line` 并入一行，报错时驱动记以偏移为键的 `bad_record`；`Identity` 读出当前会话及是否已确定；可选 `linefile.Finisher` 在一批有进展时收尾。
  - cursor 按固定顺序校验：校验和与结构、`Valid`、`Resume`，任一不过即 `Reset`。
  - 没有新行时原样返回 cursor 与空批次；否则收尾、填诊断的 `Source`、压缩、编码新位置。
- **`linefile.Identify`**：`Start` 后经 `linefile.Head` 逐行交给同一个 `Line`（批次丢弃），`Identity` 已确定即停。
  - `Head` 与 `Read` 共用读行循环，行的形式与偏移相同。上限是原始字节 `1 MiB + 1`、解码后 64 条记录与 1 MiB；跨过上限的行不交付，压缩流因原始上限截断而解码失败也算到达上限。
  - 到上限仍未确定时用状态里已有的会话。探测与解析只在决定归属的记录落在上限之外时不同，写入前的校验报为冲突。
  - Claude Code 的版本检测也用 `Head`。

### 文件布局（`provider/filesource`）

- `Layout` 提供 `Detect`、`Inventory`、`Route`、`Stat`，provider 嵌入它并只声明路径规则。`Watch` 目录存在即已安装，也是唯一的监听根；`DataDir` 用于展示与另存时的目录排除；`Version` 可选。
- `Match` 给出相对路径是否是来源及其种类（`filesource.Kind`），`Files` 是带种类的固定文件，`Mode` 按种类给出模式（缺省 `Incremental`）。
- 多种来源时每种一个 `Machine` 与 cursor 类型，`Parse`、`Identify`、`CatalogFor` 按 `KindOf(ref)` 分派；`KindOf` 不认得的 ref，`Parse` 报 `ErrBroken`。
- `Inventory` 遍历 `Roots`（`Descend` 为假的目录跳过），只收普通文件，遍历中消失的忽略。`Classify` 是路径到种类的唯一解释，`Inventory`、`Route`、`Stat` 共用它；`Rel` 供 provider 从相对路径解释会话身份。
- `Route` 从不报 `Rescan`。指纹由大小与修改时间编码。
- `filesource` 的契约测试借 `linefile.Parse` 组装最小 provider，所以分层规则允许它导入 `linefile`。

### 记录目录

- 行格式的 provider 实现可选接口 `linefile.Cataloged`（`Catalogs()`、`CatalogFor(ref)`），保护层透传它。
- 它是唯一的可选接口：保护层要为每种可选接口的组合各写一种包装，所以新能力放进 `Info` 或 `Provider`，不再新增可选接口。只有开发命令的 `Census` 在生产代码里使用它，不值得为它改冻结的 `Info`。
- 目录声明每种记录类型处理或忽略；`<父>/*` 只覆盖直接下一级，只能用于忽略。目录的 `Kind` 复用解析器的取类型函数。
- 解析器把已解码的类型交给 `Catalog.Report`，目录外的类型以 `kind:<类型>` 为键记 `unknown_record`。载荷内未登记的值（如内容块类型、结束原因）用 `linefile.ReportUnknown` 记同样的诊断，一批内每种只记一次。

### 契约测试

- **`providertest.RunFile`**，每次调用检查：
  - 上述 `Parse` 规则与诊断；`Inventory`、`Route`、`Stat` 三者一致。
  - 每个会话单元的 `Identify` 只能成功或 `ErrProjectUnknown`，成功时会话键与工作目录和完整解析一致。
  - 轮次的 `End` 只按 `open` → `unknown` → 终态（`completed`、`interrupted`、`error`）前进，`EndedAt` 设置后不清空。
  - 压缩前后入库相同；在只读冻结的 home 上运行。
  - 快照不变量：provider 不填 `RepoID`；最后活跃不早于开始；正文不长于字节数（只有工具与推理条目可以更短）；工具调用有名称，`ResultItemSeq` 指向同一轮的工具结果。时间可以未知。
- **编码样例**：样例的 `Files` 是明文；磁盘上只有编码格式的来源（如 zstd 多帧）设置 `FileCase.Encode`。契约测试写盘前都经它编码；截断、改写前缀、逐段写入都先作用在明文上再编码，行数与目录消融也按明文计。逐字节截断编码后文件的情况由该 provider 自己的测试覆盖。
- **采集覆盖**：`provider.Fields` 的每个字段，provider 声明 `Captured`、`Absent`（格式里没有）或 `Missing`（格式里有或可能有，尚未采集）。
  - `providertest.Coverage` 检查已采集的字段至少有一个样例产出，其余字段没有样例产出。
  - 样例分不出 `Absent` 与 `Missing`，这一区分来自真实数据的核实，写在各 agent 的“采集覆盖”里；`provider/all` 的测试要求每个 `Absent` 与 `Missing` 字段在那里点名。全部声明汇总在[采集覆盖矩阵](#采集覆盖矩阵)。
- **记录目录**：`providertest.Catalog` 检查样例里的类型都已登记（刻意测试的未知类型列在 `Unknown` 里且必须报出诊断）、每个处理类型都有样例，并逐类型消融：把该类型的行换成等长空对象，处理类型至少在一个样例里改变结果，忽略类型从不改变结果。`provider/all` 的测试要求每个忽略类型在该 agent 一节点名并写明原因。
- `archtest` 要求跑 `RunFile` 的也跑 `Coverage`，有 `CatalogFor` 的也跑 `Catalog`。

## 采集覆盖矩阵

各 provider 对 `provider.Fields` 的声明一览：✓ 已采集，— 格式里没有（`Absent`），○ 格式里有或可能有、尚未采集（`Missing`，待补）。每格的理由与补齐所需的核实写在对应 agent 一节的“采集覆盖”里。表由 `TestProviderDocCoverageMatrixMatchesDeclaredCoverage` 按各 provider 的 `Coverage` 生成并比对，改了声明就按测试输出替换此表。

| | Codex | Claude Code | OpenCode | Grok Build | Kimi | DeepSeek Harness |
|---|---|---|---|---|---|---|
| `session.cwd` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `session.branch` | ✓ | ✓ | ○ | ○ | — | — |
| `session.repo` | ✓ | — | ○ | — | — | — |
| `session.version` | ✓ | ✓ | ✓ | — | — | — |
| `session.title` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `session.parent` | ✓ | ✓ | ✓ | ✓ | ○ | ○ |
| `turn.native_id` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `turn.model` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `turn.ended_at` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `turn.interrupted` | ✓ | ✓ | ○ | ✓ | ✓ | ○ |
| `turn.error` | ✓ | — | ✓ | ✓ | ○ | ✓ |
| `item.reasoning` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `item.tool_call` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `item.compaction` | ✓ | ✓ | ○ | — | ○ | ○ |
| `tool.args` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `tool.result` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `tool.ok` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `tool.duration` | ✓ | ○ | ○ | — | ○ | ✓ |
| `usage.tokens` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `usage.cache_read` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `usage.cache_write` | ✓ | ✓ | ✓ | — | ✓ | ✓ |
| `usage.cost` | — | ○ | ○ | — | — | — |
| `attachment.image` | ✓ | ✓ | ○ | — | ○ | ○ |
| `attachment.document` | — | ✓ | ○ | — | ○ | ○ |
| `attachment.file` | ○ | ○ | ○ | — | ○ | ○ |

## 诊断分类

| Code | 含义 |
|---|---|
| `bad_record` | 完整的一行不能解码为该格式的记录 |
| `unknown_record` | 记录类型不在 provider 的记录目录里（既未处理也未登记为忽略） |
| `bad_attachment` | 附件块缺少来源或内联数据无效，未备份 |
| `unsupported_attachment` | 附件来源不是可备份的内联数据（如外部 URL），未备份 |
| `identity_conflict` | 同一输入的身份字段互相矛盾，未合并 |

诊断以（来源, Key）识别，存储保留首次出现的一条，见 [store.md](store.md)。

## Claude Code

来自本机 13 个主文件与 5 个子 agent 文件；实现与语义断言见 `internal/provider/claudecode/`。

**文件与身份**
- 主会话 `~/.claude/projects/<编码后的 cwd>/<会话ID>.jsonl`，子 agent `<父会话ID>/subagents/agent-<agentID>.jsonl`；只发现这两种路径。
- 主会话键取文件名而不是记录的 `sessionId`：恢复的会话写到新文件时沿用原 `sessionId`，按它取键会让后一个文件覆盖前一个。子会话键为 `<父会话ID>/agent-<agentID>`，`ParentID` 为父 ID（子文件的 `sessionId` 实际是父 ID）。不读 `.meta.json` 与 `custom-title.json`。
- 已知遗留：在另一目录恢复会话时，可能在新项目目录下写入同名文件，两个文件共用一个键而互相覆盖。本机没有这种文件，无法核实副本是否含旧文件的完整历史，所以暂不处理；出现时先跑 `make dev-claude-audit MODE=duplicates`（[dev.md](dev.md#命令)）：新文件以旧文件全部记录开头且旧文件不再增长，就在发现阶段只留新文件，否则报归属冲突。
- `cwd`、`gitBranch`、`version`、`timestamp` 取自记录。会话中途 `cd` 会改变记录的 `cwd`，所以会话工作目录固定取第一条参与解析的记录，否则归属会在采集中途变化。没有 remote URL，仓库保持未知。

**轮次与条目**
- 轮次由 `user` 记录或合格排队投递里的真实文本、image、document 开始；`promptId` 为原生 ID。正文只留文字，图片与文档作为附件；只有附件的输入正文为空串。
- 不作为用户输入：工具结果、`isMeta`、仅供显示的注入、纯系统提醒、本地命令输出、任务通知、接续提醒、其他会话消息。开头完整的 `<system-reminder>` 剥离后的真实输入保留；明确的通知或命令输出带图片也不建轮。
- 主文件排除 `isSidechain`，子文件接受自己的 sidechain 输入（全局排除会丢失子 agent 轮次）。
- `stop_reason == "end_turn"` 为完成，`[Request interrupted…` 为明确中断；新输入到来时上轮未结束记为 `unknown`。可重试的 `system/api_error` 不结束轮次。迟到的中断可把 `open`、`unknown` 修正为 `interrupted`，不覆盖已有终态。
- 无前置输入的助手响应放进起点未知的轮次，不伪造用户条目。响应按 `message.id` 或记录 UUID 固定存储轮次，工具结果固定到调用轮次；`parentUuid` 只传递后续新响应的输入上下文，迟到的旧块与旧结果不搬轮次、不改变当前输入。未知父链回退到当前输入。
- 块身份：响应 ID + `apiBlockIndex` + 记录内位置，老记录退回 UUID + 位置，再退回行偏移。重复块不新增条目，同一文本块更新覆盖原条目。
- `text` 为正文，`thinking` 为推理，`redacted_thinking` 只记长度，`tool_use` 为工具调用；签名不保留。`tool_use.id` 对应 `tool_result.tool_use_id`，结果可逆序、迟到或缺失，`OK` 为 `!is_error`。
- 附件：用户消息与 `tool_result` 里的 `image`、`document` 块，`source.type` 为 `base64` 解码、为 `text` 存原文，文档名取 `title`；其他来源或无效数据每块记一条诊断。附件只在用户条目首次建立时写入。
- `system/compact_boundary` 与 `isCompactSummary` 是压缩条目，不开新轮次。

**排队投递**
- `attachment.type=queued_command` 的正文在 `attachment.prompt`。复用普通 user 的正文分类；`isMeta`、peer、任务通知等非 human 来源不作为输入，但仍保留父链上下文。
- 逻辑输入经 `source_uuid`、`delivery_id`/`deliveryId`、`promptId` 关联，跨载体或重复投递只开一轮；无身份字段时用行偏移，不按文本去重。身份别名矛盾时记 `identity_conflict`，不合并。
- 时间取投递记录的 timestamp，缺失时回退到 `attachment.timestamp`；轮次序号按首次有效输入的文件顺序产生，不按排队时间回插，否则主键会随批次边界变化。

**用量、标题与记录目录**
- 每次响应一条用量，键为 `message.id`；分块重复携带的 `message.usage` 以最后一条覆盖，不累加。缺失或 null 保持未知。模型取 `message.model`。
- `custom-title.customTitle` 按文件顺序最后一次为准。
- `claudecode.Catalog` 处理 `user`、`assistant`、`system`、`custom-title`、`attachment/queued_command`；忽略 `attachment/*`（提示、日期等注入）以及不含会话正文的元数据与状态记录：`agent-name`、`api-request`、`api-request-blob`、`api-request-shape`、`atis-latch`、`cost-state`、`file-history-delta`、`file-history-snapshot`、`last-prompt`、`mode`、`pr-link`、`queue-operation`、`relocated`、`tools-used`、`worktree-state`。所有记录先解码公共头（type、uuid、parentUuid、isSidechain）再解释载荷，所以被忽略或未知的记录仍连接父链；消融若因此误判，需改为保留公共头的替换。

**cursor**
- 只存身份与待关联信息（记录 UUID → 输入上下文、响应归属、输入别名 → 轮次、每块 64 位内容哈希），不存正文。
- 查找表不按轮次回收：真实数据有上千次查找回溯 10–49 轮，而会话平均约 44 轮，回收省不下空间却会丢关联。实测 cursor 约为文件的 3%，最大 3 MiB；成为瓶颈时按内容压缩，而不是丢弃轮次。

**采集覆盖**
- 格式里没有：`session.repo`（无 remote URL）、`turn.error`（没有表示轮次以错误结束的记录）。
- 未采集 `attachment.file`：`@文件` 附件本机所见都是压缩后自动重读的文件，对应不到哪次用户 `@`；需先在样本里找到稳定的对应字段。
- 未采集 `usage.cost`：`cost-state` 是会话累计还是逐响应费用尚未核实。
- 未采集 `tool.duration`：`toolUseResult` 里的耗时字段与单位尚未核实。

## Codex

来自本机抽样（CLI 0.118–0.167，35 个压缩会话与 40 个未压缩会话）。

**文件**
- 正在写的会话 `~/.codex/sessions/YYYY/MM/DD/rollout-<时间>-<id>.jsonl` 只追加；结束后压缩为同名 `.jsonl.zst`（`archived_sessions/` 下全是压缩文件），路径随之改变，压缩文件不再变化。单行最长约 2.1 MB。

**会话与轮次**
- 每行有 `type`、`payload`、`timestamp`、`ordinal`。一个 rollout 文件一个会话，键取文件名末尾的线程 ID；新版恢复文件名为 `rollout-<时间>-<原ID>_<新ID>`。
- 头部 `session_meta` 给 `id`、`cwd`、`git`、`cli_version`，子 agent 的父会话在 `source.subagent.thread_spawn.parent_thread_id`。分叉文件先写自己的头部再写父头部副本；恢复文件只有原会话的头部。元数据取 `id` 与文件名相同的头部，没有时取最先出现的；`Identify` 见到自有头部即确定。恢复文件与原会话没有关联字段，作为独立会话保存。
- 轮次由 `task_started` 开始，`task_complete` 或 `turn_aborted`（中断）结束，都带 `turn_id`。迟到的 `item_completed` 按 `turn_id` 归回原轮；第一个结束事件为准。评审模式的条目带一个没有 `task_started` 的 `turn_id`，单独成一轮并一直为 `open`。
- 条目只取 `event_msg/item_completed` 一套流（`UserMessage`、`AgentMessage`、`Reasoning`、`CommandExecution`、`McpToolCall`、`FileChange`、`ContextCompaction` 等）；`response_item` 是模型原始输入输出，其中 `role=user` 混有注入上下文，两套同取会重复。
- `Reasoning` 之后的原始推理只补充该条目的加密长度；`encrypted_content` 只记长度。
- 模型取 `turn_context.model`；仓库 `git.repository_url` 原样保存。

**图片**
- 用户图片：`UserMessage` 只有指向已删除剪贴板文件的 `local_image`；图片内容在之前 `response_item` `role=user` 消息的 `input_image` data URL 里，可能隔着 `role=developer` 消息。解析器暂存这些图片挂到随后的用户条目，遇到其他记录则丢弃。暂存的图片随 cursor 保存（批次边界恰在中间时，单张最多 5 MiB）；不改为回读，因为回读 `.zst` 需要从头解压，为少见情况不值得。分叉会话复制的父历史里的图片已在父会话采集。
- 工具输出图片：`function_call_output`、`custom_tool_call_output` 里的 `input_image` 按 `call_id` 挂到工具结果条目；`McpToolCall` 的完成事件总在输出前 1–2 行，所以 cursor 只留最近 8 个结果。`exec`、`view_image`、`wait` 等没有完成事件的工具不采集，其图片也不备份；要支持需先证明从 `response_item` 补建不会与事件流重复。

**用量**
- 有 `token_usage_record` 的会话只用它（`Key` 为 `response_id`）；否则用 `token_count` 的 `info.last_token_usage`（`Key` 为 `ordinal`）。两者不能合并：`token_count` 会漏报响应。`token_count` 累计值不变是重复通知，增长按增量计（较早格式也会漏报单次事件），第一条或下降时用 `last_token_usage`；首个轮次前的累计值只作起点。累计值不能用来核对：分叉或接续的会话带着继承的累计值。
- token 字段缺失或 `null` 保持未知，与 0 区分。

**标题**
- 标题在 `~/.codex/session_index.jsonl`（每行 `id`、`thread_name`、`updated_at`，同一会话以最后一行为准），是 `Annotation` 单元（种类 `session_index`）。

**记录目录**
- `codex.Catalog` 按“顶层类型 / `payload.type` / `item.type`”登记。忽略：`event_msg/*`（流式过程或 `item_completed` 的副本）；`response_item/*`（原始输入输出，正文与工具取自事件流）；`event_msg/item_completed/SubAgentActivity`（结构未核实，子 agent 在自己的文件里采集）；`compacted`（加密压缩块，压缩条目取自 `ContextCompaction`）；`world_state`、`inter_agent_communication_metadata`、`thread_settings_applied`（不含正文或元数据）。
- `item_completed` 还有未登记的条目类型，会以 `unknown_record` 出现，按诊断逐个核实后登记。

**采集覆盖**
- 格式里没有：`usage.cost`（只有 token 数）、`attachment.document`（样本中没有文档输入）。
- 未采集 `attachment.file`：`local_image` 只是已删除的剪贴板路径；`~/.codex/attachments` 的粘贴文件没有被会话引用。

## OpenCode

来自 `make dev-opencode-audit` 对本机库副本的统计（9 个会话，版本 2.3.0 与 2.4.3），样本小，格式仍在迁移；实现与语义断言见 `internal/provider/opencode/`。

**文件与身份**
- `~/.local/share/opencode/opencode.db`，SQLite WAL；时间列为毫秒整数。目录存在即已安装。不读 `XDG_DATA_HOME`：provider 不读环境变量，只用 home。`Detect` 不给版本：版本在每个会话行里，取它需要读库快照。
- 只读这三张表；同库的 `credential`、`account` 等表**不读**。
  - `session_v2`：每行一个会话，`directory` 为工作目录，`parent_id` 为父会话，另有 `title`、`version`、`time_created`/`time_updated`；行被原地更新。
  - `session_message`：`(session_id, seq)` 唯一，`type` 为 `user`、`assistant`、`idle`，`data` 是 JSON；行会被原地更新。
  - `session_part`：`(message_id, ordinal)` 唯一，`type` 为 `text`、`reasoning`、`tool`；本机只出现在 assistant 消息下。
- 每个会话一个 `Replace` 单元（`Path` 是库文件，`Unit` 是会话 ID），没有删除标记，会话行消失即来源消失。指纹由会话的 `time_updated` 与消息、part 各自的行数、最大 `time_updated`、`time_updated - time_created` 之和组成：只看最大值时，会话行时间晚于 part 的原地更新会掩盖这次更新；之和随任一行时间前进而变。行被改写却不更新 `time_updated` 时发现不了。库文件或 `-wal` 的事件 `Route` 报 `Rescan`，其他文件（`-shm`、日志）不触发。

**轮次与条目**
- 消息按 `seq` 排序。`user` 开始一轮，`data.text` 为正文，消息 ID 为轮次原生 ID；其后的 `assistant` 归入这一轮；`idle` 结束这一轮，`outcome` 为 `succeeded` 记完成、`failed` 记出错，时间为结束时间。新的 `user` 到来时未结束的轮次记 `unknown`，最后一轮没有 `idle` 为 `open`；`idle` 之后、下一个 `user` 之前的助手消息放进起点未知的轮次。
- 助手正文先取 `data.content[]` 的 `text`，再按 `ordinal` 取该消息的 part：`text` 为助手消息，`reasoning` 正文为空、`native.reasoningEncryptedContent` 只计长度，`tool` 生成调用与结果。本机有 part 的消息 `content` 为空，两者都有时都保留，不按文本去重。
- 工具：`call_id`（缺失时用 `data.id`）为原生 ID，`name` 为名称，`state.input` 压缩为参数摘要；`state.status` 为 `completed` 或 `error` 时，`state.content[]` 的 `text` 拼成结果，成败按状态；`pending`、`running` 没有结果。
- 用量每条助手消息一行（键为消息 ID）：`tokens.input`、`tokens.output`、`tokens.cache.read`、`tokens.cache.write`；`tokens.reasoning` 是否已含在 `output` 里未核实，不另记。轮次模型取最后一条助手消息的 `model.id`。
- 未登记的值记 `unknown_record`，键为 `kind:<位置>/<值>`：消息 `message/`、`content[]` 的 `content/`、part `part/`、非 assistant 消息下的 part `<消息类型>_part/`、`idle` 的 `outcome/`（轮次记 `unknown`）、工具 `tool_status/`（没有结果）、工具结果 `tool_content/`。`data` 不是 JSON 的消息或 part 记 `bad_record`（键 `message:<ID>`、`part:<消息ID>/<ordinal>`）并跳过。

**只读读取方式**
- 为什么用快照：只读打开 WAL 库也会写 `-shm`，违反只读；`immutable=1` 不写文件，但读不到尚未检查点的 WAL 内容。
- `internal/snapshot` 把库与 `-wal` 用 `os.Open` 复制为数据目录 `snapshots/` 下的快照再读：复制前后比较大小与修改时间，不一致就重试（最多 `snapshot.Attempts` 次，之后按暂时不可读处理）。
- 来源未变时复用同一份快照，变化后新快照接替，旧快照在最后一个使用者释放后删除。
- 每个进程一个子目录，进程正常退出时删除。崩溃留下的子目录在没有 asx 进程运行时可以手动删除；自动清理需要判断目录是否仍属于在运行的进程，现在不做。
- opencode 只打开快照（`query_only`），是 `archtest` 里唯一允许导入 `database/sql` 与驱动的 provider 包；出现第二个数据库型 agent 时再抽公共包。快照目录由 `app` 注入，`provider/all` 的调用方各自负责关闭。
- 契约测试：`providertest.RunFile` 只适用文件型来源，opencode 在包内对手写的小库检查清单、路由与 `Stat` 一致，原地更新与删除改变指纹，删除即 `fs.ErrNotExist`，读到仍在 WAL 里的行，只读目录上运行且不改动 agent 目录，覆盖声明与样例一致，以及存储不变量。

**采集覆盖**
- 未采集 `session.branch`、`session.repo`：`project` 表有版本控制信息，与会话的对应关系尚未核实。
- 未采集 `turn.interrupted`：本机只见过 `succeeded`、`failed` 两种 `outcome`，中断如何表示未知。
- 未采集 `item.compaction`：会话有 `time_compacting` 列，但本机没有压缩记录样本。
- 未采集 `tool.duration`：part 的 `time.ran` 与 `time.completed` 的含义尚未核实。
- 未采集 `usage.cost`：`cost` 的单位与是否逐响应计费尚未核实。
- 未采集 `attachment.image`、`attachment.document`、`attachment.file`：`files[]` 与 `blob`/`blob_ref` 在本机都为空。

## Grok Build

Grok Build 是 Cursor 改名后的应用（3.34 起，安装包仍是 `Cursor.app`）。来自本机两个目录的结构统计（只计键、类型与枚举值）：新目录 141 个会话，旧目录 173 个主会话与 511 个子 agent 文件；实现与语义断言见 `internal/provider/grokbuild/`。

**文件与身份**
- 新版写 `~/.grok/agent-host-daemon/projects/<编码后的目录>/agent-transcripts/<会话ID>/<会话ID>.jsonl`；改名前写 `~/.cursor/projects/` 下的同样结构，子 agent 在 `…/<父会话ID>/subagents/<会话ID>.jsonl`（新目录本机没有子 agent 文件）。两个目录格式相同，同一个 provider 读取，agent 标识 `grokbuild`；任一目录存在即已安装，`DataDir` 为 `~/.grok/agent-host-daemon`，格式里没有版本。只追加；会话键取文件名，子 agent 的 `ParentID` 取父目录名。
- 改名时旧会话被复制到新目录，ID 不变：本机 136 个里 111 个与旧文件逐字节相同，25 个原在 `empty-window` 下的被重新生成并放进真实项目目录，内容与旧文件不同。所以同一个主会话 ID 两边都有时只读新目录：
  - 清单里去掉旧文件，旧文件的事件不路由；旧文件 `Stat` 报 `fs.ErrNotExist`，使已采集的旧来源被移除。
  - 新文件的事件同时路由旧文件，迁移发生在采集期间时旧来源随之移除。
  - 按 ID 查找另一边的文件要列出该根目录下的项目目录（本机几十个），所以只在主会话上做；子 agent 只在旧目录，总是读取。没迁移的旧会话照常从旧目录读。
- 不读旧版 IDE 库 `~/Library/Application Support/Cursor/User/globalStorage/state.vscdb`（本机约 10 GB）与 cursor-agent CLI 的 `~/.cursor/chats/*/*/store.db`：前者按快照方式读每次要复制整个库，后者样本太少、格式未核实。
- 两个目录各用一个 `filesource.Layout`，清单合并两边的 `Watch`：它们的共同上级只有 home，不能用一个监听目录。
- 标题取新目录的 `sessions/<会话ID>/meta.json`：每个文件是一个 `Annotation` 单元（会被整体重写，所以整读），`title` 去掉首尾空白后非空才写标题，时间为 `updatedAtMs`；`sessionId` 与目录名不同记 `identity_conflict`，不是 JSON 或超过 1 MiB 记 `bad_record`。新目录的监听点因此是 `~/.grok/agent-host-daemon`（`projects` 与 `sessions` 的上级），同目录的 `session.sqlite` 及其 WAL、`versions/` 等文件不路由。迁移来的旧会话也有 `meta.json`，所以旧目录里没迁移对话记录的会话同样能拿到标题。
- 同一文件的 `workspacePaths` 不用作工作目录：会话单元的归属要在对话记录里确定，改用它需要让归属读第二个文件；本机 132 个与目录名一致、9 个不同，差异原因未核实。`session.sqlite` 不读。
- 每行是 `{role, message: {content: [...]}}` 或 `{type: "turn_ended", status}`；没有 ID、时间戳、模型与用量字段。
- 工作目录不在记录里。项目目录名把绝对路径里除 ASCII 字母数字外的字符都换成 `-`，有损（`/a/b-c` 与 `/a/b/c` 同名），所以：
  - 从助手 `tool_use` 参数的绝对路径（`path`、`working_directory`、`target_directory`）里找上级目录中编码后恰好等于目录名的一个，同一条记录里唯一才采用。只看记录、不探测文件系统，结果不随磁盘变化。
  - 之后的记录得出另一个目录时记 `identity_conflict`，不改归属。子 agent 经父会话归属，不需要自己的工作目录。
  - 找不到时会话归属未知：旧目录约四分之一的主会话如此（没打开文件夹的窗口目录名是数字或临时目录，或会话里没有绝对路径）。用 `meta.json` 的 `workspacePaths` 或探测文件系统可以补一部分；后者让归属随磁盘变化，所以不做。

**轮次与条目**
- `user` 记录开始一轮，`turn_ended` 结束：`success` 完成、`aborted` 中断、`error` 出错，其他状态记 `unknown` 并诊断 `kind:turn_ended/<状态>`。较早的文件（本机 37 个）完全没有 `turn_ended`，另有一部分文件只在部分轮次后写它，这些轮次只能记 `unknown`。新的 `user` 到来时未结束的轮次记 `unknown`，最后一轮没有结束记录为 `open`；`turn_ended` 之后、下一个 `user` 之前的助手记录放进起点未知的轮次。
- 没有 `<user_query>`、正文只由 `<标签>…</标签>` 块组成的 `user` 记录是注入的上下文（单独的 `<timestamp>`、`<dynamic_tools>` 等工具目录），不开轮次、不结束上一轮；其中最近的时间给下一个没有自带时间的输入。本机约 440 条这种记录，都在真实输入之前。
- 用户正文取 `<user_query>` 内文字，没有该标签时取去掉 `<timestamp>` 的全文（子 agent 的任务就是不带标签的纯文本）。轮次开始时间取 `<timestamp>`（如 `Thursday, Jan 1, 2026, 9:05 AM (UTC+8)`），按括号里的偏移换算为 UTC，只精确到分钟；解析不了时为未知。会话开始与最后活动时间取轮次开始时间的最小与最大值。
- 助手 `text` 为助手消息，`tool_use` 为工具调用，`name` 为名称，`input` 压缩为参数摘要；记录里没有工具结果，调用都没有结果条目。其他内容块诊断为 `kind:content/<类型>`。
- `grokbuild.Catalog` 处理 `user`、`assistant`、`turn_ended`，没有忽略的记录种类；cursor 只存当前轮次与会话元数据。

**采集覆盖**
- 格式里没有：`session.repo`、`session.version`、`turn.native_id`、`turn.model`、`turn.ended_at`、`item.reasoning`、`item.compaction`、`tool.result`、`tool.ok`、`tool.duration`、`usage.tokens`、`usage.cache_read`、`usage.cache_write`、`usage.cost`。
- 格式里没有附件内容：`<image_files>` 里只有外部文件路径，provider 不跟随读取，所以 `attachment.image`、`attachment.document`、`attachment.file` 都没有。
- 未采集 `session.branch`：`SetActiveBranch` 工具的 `branchName` 是 agent 切换的分支，未必是会话所在分支；需要先核实它与会话开始时分支的关系。

## Kimi

来自 Kimi 桌面版 3.2.31 内嵌的 Kimi Code 运行时，本机 16 个会话目录（8 个对话、8 个标题运行）的结构统计（只计键、类型与枚举值，协议 1.4 与 1.5）；实现与语义断言见 `internal/provider/kimi/`。没有装独立的 Kimi Code CLI，它的数据目录未核实，所以不读。

**文件与身份**
- 数据目录 `~/Library/Application Support/kimi-desktop/daimon-share/daimon/runtime/kimi-code/home/`，会话在 `sessions/<项目目录>/<会话ID>/`：`agents/main/wire.jsonl` 是只追加的事件记录，`state.json` 是会话状态（会被整体重写）。会话键取对话目录名（`conv-…`）。`sessions` 目录存在即已安装；格式里没有应用版本。
- 只读 `agents/main`：本机没有其他 agent 目录，子 agent 的位置与格式未知。`tasks/`、`logs/`、`notify/`、`presence/` 与 `session_index.jsonl`、`projects.json` 不读。
- 工作目录不在事件记录里。归属与解析开始时读同一会话目录的 `state.json`：取 `workDir`，旧格式取 `cwd`；读不到或不是 JSON 时归属未知，解析报错。`session_index.jsonl` 也有 `workDir`，但它是全部会话的共享索引，读它要让每个会话依赖另一个文件的变化，所以用会话自己的 `state.json`。
- 会话目录有两种，由 `state.json` 的 `custom.sessionKind` 区分，目录名前缀与之一致：`conv-…` 是对话（`conversation`），`ctitle-…` 是 Kimi 为对话生成标题的后台运行（`conversation-title`），它的 `custom.runId` 等于所属对话的 `custom.conversationKey`。标题运行不是来源单元：它的文件只作为对话标题的依赖读取，不按对话解析、没有归属。
- 标题：对话的 `state.json` 是一个 `Annotation` 单元，是该对话标题唯一的写入者。
  - `isCustomTitle` 为真时 `title` 是用户改的标题（本机没有改过名的样本，按字段名推断），直接写入；为假时 `title` 只是首条输入的截断，不用。
  - 否则在同一项目目录的 `ctitle-…` 里找 `runId` 等于本对话 `conversationKey` 的标题运行，取其 `agents/main/wire.jsonl` 最后一个 `turn.prompt` 之后所有 `text` 片段拼接、去掉首尾空白，时间为最后一个片段的时间。多个标题运行对应同一对话时取时间最晚的，时间都未知时取目录名最大的。
  - 标题运行的 `state.json` 读不了或不是 JSON 的跳过（它可能属于任何对话）；对话记录超过 1 MiB 在对话的单元上记 `bad_record`（键 `title_run:<目录名>`）。
  - 不检查 `conversationKey` 在对话之间是否唯一：检查要让每个对话读同目录所有对话的状态。
  - 对话的 `state.json` 不是 JSON、字段类型不符或超过 1 MiB 记 `bad_record`。它有两种格式，都接受：`workDir` 加 ISO 字符串时间；`id`、`cwd` 加毫秒整数时间。
- 标题的依赖：
  - 对话 `state.json` 单元的指纹在文件本身之外，加上同一项目目录所有标题运行的 `state.json` 与 `agents/main/wire.jsonl` 的大小和修改时间（不存在也计入），清单里每个项目只算一次；标题运行这两个文件的事件路由到同一项目目录所有对话的 `state.json`。
  - 所以标题运行先于或晚于对话出现、对话后来改了 `conversationKey`，标题都会跟着更新。代价是标题运行变化时同目录每个对话都重读一次，而标题运行只在生成标题时写入，次数很少。
  - `providertest.RunFile` 要求样例的每个文件都是单元，所以 kimi 的契约测试只用不含标题运行的样例，标题依赖由包内测试检查。

**轮次与条目**
- 每行 `type` 加 `time`（毫秒整数，少数为 ISO 字符串）。
- `turn.prompt` 开始一轮，`input[]` 的 `text` 拼成用户正文，其他类型诊断为 `kind:input/<类型>`。`turn.steer` 是轮次中途的补充输入，作为用户条目加进当前轮次。
- 轮次原生 ID 取这一轮第一个循环事件的 `turnId`（字符串）。1.5 协议顶层记录（`turn.prompt`、`turn.cancel`、`turn.ended`）也带 `turnId`，但它是整数计数，与事件里的不同，不用。
- Kimi 桌面版在每条输入开头注入一行 `<meta awareness="…" timestamp="…" />` 给模型，不是用户写的：用户正文开头的这一行（自闭合 `meta` 标签加换行）去掉，正文其他位置的不动。
- 结束：`step.end` 的 `finishReason` 为 `end_turn` 记完成（`tool_use` 继续，其他诊断为 `kind:finish/<值>`）；`turn.cancel` 记中断；`turn.ended` 的 `reason` 为 `completed` 记完成，其他记 `unknown` 并诊断 `kind:turn_ended/<值>`。先到的结束为准，结束记录的时间为结束时间。新的 `turn.prompt` 到来时未结束的轮次记 `unknown`，最后一轮没有结束为 `open`。
- `context.append_loop_event` 按 `event.type` 解释：`content.part` 的 `text` 为助手消息、`think` 为推理（明文）；`tool.call` 的 `name` 与 `args` 生成调用，`toolCallId` 关联随后的 `tool.result`，`result.output` 为结果，成败为 `!isError`；结果只在调用所在轮次等待，跨轮的结果丢弃。
- 模型取这一轮最后一个 `llm.request` 的 `model`。用量取 `step.end` 的 `usage`，每步一行，键为 `messageId`：`inputOther` 为输入（不含缓存），`inputCacheRead`、`inputCacheCreation` 为缓存读写，`output` 为输出。`usage.record` 是同一用量的副本，不另记。
- `kimi.Catalog` 处理 `turn.prompt`、`turn.steer`、`turn.cancel`、`turn.ended`、`llm.request` 与上述四种循环事件；忽略不含会话正文或是副本的记录：`context.append_loop_event/step.begin`、`context.append_message`（发给模型的上下文副本，混有注入内容）、`usage.record`、`prompt.completed`（`turn.ended` 的副本）、`metadata`、`config.update`、`permission.set_mode`、`tools.register_user_tool`、`tools.set_active_tools`、`tools.update_store`、`tools.settled`、`tool_select.initialized`、`llm.tools_snapshot`、`changeNotifier.snapshot`、`profile.bind`、`environment.set_binding`、`token_counting.measured`、`token_counting.turn_recorded`、`daimon.conversation.inlineUi.versions`。

**采集覆盖**
- 格式里没有：`session.branch`、`session.repo`、`session.version`、`usage.cost`。
- 未采集 `session.parent`：本机没有子 agent 记录。
- 未采集 `turn.error`：本机只见过 `completed` 与取消，出错如何表示未知。
- 未采集 `item.compaction`：本机没有压缩事件样本。
- 未采集 `tool.duration`：调用与结果都有时间，但 `tool.result` 不带轮次，耗时语义（排队、审批）未核实。
- 未采集 `attachment.image`、`attachment.document`、`attachment.file`：本机输入只有 `text`，附件格式未知。

## DeepSeek Harness

来自 DeepSeek Harness 桌面版 0.3.0-rc.1，本机 2 个会话的结构统计（只计键、类型与枚举值，日志版本 4）；实现与语义断言见 `internal/provider/deepseek/`。

**文件与身份**
- 数据目录 `~/.dsh/`，会话在 `sessions/<编码后的工作目录>/session-<UUID>/session.v4.jsonl.zstd`。`sessions` 目录存在即已安装；格式里没有应用版本。应用可以用 `DSH_HOME` 改数据目录，只读默认位置：桌面应用的环境变量从这里拿不准。`session.lock`、`~/.dsh/storages/`（工作区表与投影缓存）、`profiles/` 不读。
- 日志是 zstd 压缩的 JSONL，每次追加写一个独立帧，每帧解压后是完整的行。按 `Incremental` 续读解压后的字节流（`linefile.Zstd`）；最后一帧写到一半时解码遇到的意外结尾按流结束处理，那部分等下次再读。
- 会话键取目录名（含 `session-` 前缀），与首行 `session` 记录的 `id` 相同，不同时记 `identity_conflict`。工作目录取首行的 `cwd`，开始时间取 `createdAt`；目录名是工作目录的有损编码，不用。

**轮次与条目**
- 记录是 `type`、`seq`、`time`（毫秒）与 `data`。`turn/start` 开始一轮，`data.turn`（整数）为轮次原生 ID；`turn/end` 的 `reason.kind` 为 `completed` 记完成、`error` 记出错，其他记 `unknown` 并诊断 `kind:turn_end/<值>`。新的 `turn/start` 到来时未结束的轮次记 `unknown`。
- `user/message` 只有 `source.kind` 为 `user` 的是用户输入；`agent-instructions`、`runtime-context`、`skill-catalog`、`time-context` 是注入给模型的上下文，跳过；其他来源诊断为 `kind:user_source/<值>`。非 `text` 的输入诊断为 `kind:input/<类型>`。
- `assistant/message` 的 `content` 中 `text` 为助手消息、`reasoning` 为推理，`tool-call` 由随后的 `tool/call` 记录生成调用（`callId`、`name`、`arguments` 字符串）；`tool/result` 的 `toolCallId` 关联调用，正文为 `text` 片段，成败为 `!isError`。工具耗时取 `job/settled` 的 `finishedAt - startedAt`（以 `toolCall.callId` 关联），只有 bash 这类后台作业有，其他调用耗时未知。
- 模型取 `request/header` 的 `header.config.model`，助手消息的 `source.model` 不同时以后者为准。用量取每条 `assistant/message` 的 `usage`，键为消息 `id`：`inputTokens` 不含缓存（`totalTokens` 等于输入、输出、缓存读之和），`cacheReadTokens`、`cacheWriteTokens` 为缓存读写。
- 标题取 `session/title` 的 `title`，去掉首尾空白，后出现的覆盖先出现的（先是截取首条输入的 `fallback`，生成标题后再写一条）。
- `deepseek.Catalog` 忽略不含会话正文或是副本的记录：`system/message`（系统提示词）、`agent/inbox/spliced`（输入排队的副本）、`job/registered`（`job/settled` 已带起止时间）、`step/start`、`step/end`、`request/context`、`model/selection`（随后的 `request/header` 带同一模型）、`assistant/attempt`（流式尝试，成功时有 `assistant/message`）、`session/title-llm-request`、`session/end-seed`、`session-log-deepseek/delivery-accepted`、`permission/preset`、`sandbox/mode`、`approval/policy`。

**采集覆盖**
- 格式里没有：`session.branch`、`session.repo`、`session.version`、`usage.cost`。
- 未采集 `session.parent`：会话头有 `delegationDepth`，本机都是 0，子会话怎样指向父会话未知。
- 未采集 `turn.interrupted`：本机没有中断的轮次，`turn/end` 表示中断的 `reason.kind` 未知，出现时按未知结束原因诊断。
- 未采集 `item.compaction`：本机没有压缩记录。
- 未采集 `attachment.image`、`attachment.document`、`attachment.file`：本机输入只有 `text`，附件格式未知。
