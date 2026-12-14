# Provider：接口与各 agent 格式

签名以 `internal/provider/provider.go` 为准，文件型的行为契约以 `providertest.Suite` 为准。本文先写所有 provider 共同的语义，再记各 agent 的格式事实；格式变化以各 provider 的测试样例为准。“未见过”“所见”指核实时的真实数据。

## 接口语义

### 来源单元与模式

- 采集的单位是来源单元（`provider.Unit`）：`Ref`、模式、指纹、修改时间。
  - 文件型一个文件一个单元，`Ref.Unit` 为空；数据库型一个会话一个单元，`Path` 是库文件，`Unit` 是会话 ID。
  - 修改时间只用于补齐时最近修改优先；给不出时留零值，表示未知，排在最后，不影响正确性。
  - 指纹不透明，只比较是否相等，只用于发现变化；内容是否被重写由 `Parse` 判断。单元读到的每个文件都要进入它的指纹与路由，否则依赖的文件变了不会重读（例子见 [Kimi](#kimi) 的标题；附件副本是例外，见[附件](#附件)）。
- 模式决定怎么写入：

| 模式 | 来源 | 写入 |
|---|---|---|
| `Incremental` | 只追加的会话文件 | `Parse` 从 cursor 续读 |
| `Replace` | 会被原地修改或删除的会话（数据库行） | 每次整读，引擎整体替换该单元的数据，删除因此不需要墓碑 |
| `Annotation` | 跨会话的小索引（如 Codex 标题索引） | 每次整读，批次只含标题与诊断，引擎按项目范围过滤后覆盖写入，从不删除；整读比续读加范围变化后的回退重放简单 |

- `Replace` 与 `Annotation` 以空 cursor、不限大小调用 `Parse`，不设置 `More` 与 `Reset`。

### `provider.Provider` 的方法

- **只读**：不写 agent 数据，不调用 agent 程序。
- **`Info`**：取值固定：agent 标识、展示名、解析器版本、采集覆盖、技能目录 `SkillDir`（相对 agent home 的干净路径，空表示不支持 skill，由 `provider/all` 的测试检查；安装语义见 [client.md](client.md#安装)）。`asx status` 的四个能力布尔值由覆盖推导（`turn.model`、`usage.tokens`、`session.branch`、`session.parent`）。
- **`Detect`**：读取记录里的版本，不调用 agent；没装不是错误，空安装也算已安装。
- **`Inventory`**：列出全部单元（按 ref 排序）与监听根，没装时为空。
- **`Stat`**：单个单元的现状；已消失时返回满足 `fs.ErrNotExist` 的错误。
- **`Route`**：把事件路径映射为单元；`Rescan` 表示无法从路径确定（如数据库文件），引擎随之对账。
- **`ParserVersion`**：解析语义变化（同样输入得到不同结果）时递增，引擎随之重建该 agent 的来源；cursor 状态的结构变化不需要递增（见下文 cursor 外壳）。
- **`Parse`**：
  - 返回错误表示暂时不可读，之后重试；来源本身不能解析时返回包装 `ErrBroken` 的错误，来源变化前不再重试。坏记录不是错误，记为诊断。
  - 对 `Incremental`：cursor 为 nil 从头读；`MaxBytes` 是每批软上限（至少一条记录，`<= 0` 不限）；`More` 表示还有完整记录，用 `Next` 继续，且要求 cursor 前进；`Reset` 表示 cursor 不再适用，单独出现。
  - 同一批次可以多次带同一主键的记录，最后一份必须是最终状态；不去重，由存储按顺序覆盖（[store.md](store.md)）。
  - 诊断的 `Source` 是被解析的单元，由 `linefile.Parse` 与 `filesource.WholeFile` 统一填写，provider 不写；`Code` 取自[诊断分类](#诊断分类)。
- **保护层**：`provider/all` 给每个 provider 包一层保护，方法里的 panic 变成带 agent 与方法名的 `ErrBroken`。保护放在登记处而不是分散的调用点，免得漏掉一处。`Info` 与 `Route` 没有错误返回值，实现不能 panic。`Census` 按 agent 运行在同一保护下，记录目录与取类型函数里的 panic 也变成该 agent 的错误。

### 项目归属（`Identify`）

- 会话单元（`Incremental`、`Replace`）必须回答归属，归属未知的不采集；`Annotation` 单元没有归属。
- `SourceProject`：会话键非空且属于本 agent，工作目录（绝对路径）与父会话 ID 至少有一个。唯一的检查是 `SourceProject.Check`，`linefile.Identify`、`projects` 与契约测试都用它。
- 归属与解析出自同一份解释：文件型用 `linefile.Identify` 在有界前缀上运行解析状态机本身，数据库型用同一查询。超限或缺失保持未知（`ErrProjectUnknown`），从不退回到“全部项目”或无限制解析。

### 组装规则（`provider/assemble`）

- **时间**：RFC 3339 转 UTC 截到毫秒（`assemble.Time`），解析失败为未知；毫秒整数用 `assemble.Millis`，不大于 0 为未知。
- **正文**：工具调用与结果截断到 64 KiB（`ToolTextLimit`），其他完整保存；工具参数摘要截断到 512 字节（`ArgSummaryLimit`）。`Bytes` 是截断前长度加只计长度的隐藏内容（加密推理、`redacted_thinking`）。空正文只有用户消息留空串。
- **工具配对**：调用登记在所在轮次的 `assemble.Turn`（`ToolCall` 同时加调用条目并登记），结果到达时写入 `ResultItemSeq`、`OK` 与可选耗时。
- **轮次表**（`assemble.Turns`）：保留全部轮次，供晚到的记录回到旧轮次（Claude Code 的父链、Codex 的轮次 ID）。`Begin` 按顺序编号并设为当前；`Ensure` 按原生 ID 找到或新建；`Active`、`At`、`Find` 返回的指针在下一次 `Begin` 前有效；`Consistent` 检查编号、当前轮次与索引。
- **时间线**（`assemble.Timeline`，内嵌在 cursor 状态里，只留当前轮次）：
  - `Begin` 开新轮次并放宽会话开始时间；`Next` 在开始记录到来时先把未结束的轮次记为 `unknown`，再开新轮次（可带原生 ID）并放进批次；`Open` 在没有进行中的轮次时开一个起点未知的轮次。
  - `End` 设置终态与结束时间，先到的为准；`Close` 在新输入到来时把未结束的轮次记为给定状态，结束时间保持未知。
  - 每次推进最后活跃时间，并把会话最新状态放进批次。`Consistent` 检查轮次计数与当前轮次一致。
- 轮次如何划分、哪条记录成为哪种条目由各 provider 决定。

### 附件

- 会话文件里内联的内容（base64 图片、文档）解码后写入 `model.Attachment`，挂在出现它的条目上（`TurnSeq`、`ItemSeq`、`Index`）。缺媒体类型记 `application/octet-stream`。
- 会话只给出引用时，只读 agent 自己数据目录里保存的副本（内容寻址对象、会话媒体、项目 `assets`）：路径先映射到 provider 自己的数据目录再读（`filesource.ReadAttachment`，给了摘要时校验 sha256，给了名字时填入 `Name`），不越出这些目录；引用的副本不在时记 `bad_attachment`。
- 指向其他位置的本机文件（用户自己的文档、下载目录等）不读内容，按 agent 给的绝对路径记为引用型附件（`assemble.Reference`：`Path` 为原路径，`Data` 为空，大小取 agent 给的值，没有时为 0），由桌面应用按路径在访达中显示或打开；这些文件不归 agent 管，内容可能已变或已删除。相对路径与 URL 记 `unsupported_attachment`。
- 种类按媒体类型（`assemble.KindOf`）：`image/*` 为 `image`；PDF、Office、`text/*` 与 JSON 为 `document`；其余为 `file`。媒体类型缺失时按扩展名推断（`assemble.MediaType`）。
- 这些副本按名字引用、写入后不再改变，所以不进入来源单元的指纹与路由，是上文“读到的每个文件都要进入指纹”的例外。代价：引用先于副本写入、或副本在重建前被删除时，图片缺失，直到该来源下次重建；真实数据里副本都先于引用写入。
- 单个超过 5 MiB（`model.MaxAttachmentBytes`）只记类型、名称和大小，不存内容，防止少量大文件撑大库。
- 各 provider 用 `assemble.Attacher`（由所属轮次的 `Turn.Attacher` 按条目构造）挂附件：按出现顺序给成功的附件编 `Index`，失败的记诊断（错误满足 `errors.ErrUnsupported` 的记 `unsupported_attachment`，用 `assemble.Unsupported` 构造，其余记 `bad_attachment`；Codex 的输入图片要等所属条目出现才挂，不经 `Attacher`，诊断同样用 `assemble.AttachmentDiagnostic` 选代码）。不能解码的记一条诊断，不中断解析。附件不进入搜索；`asx read` 与导出只输出一行引用说明。

### 文件型续读（`provider/linefile`）

适用于只追加、按行分隔的文件，只用 `os.Open`。精确行为以 `read_test.go` 为准；provider 需要知道的约束：

- 位置是最后一个完整行之后的偏移，加文件前缀的 sha256，用来发现重写或截断（超出前缀的部分只能靠长度）。没有换行的末行留到下次读。
- 一批至少一行，行长度不限；回调不能保留行内容。
- 压缩文件经 `Decoder`（如 `linefile.Zstd`）转成字节流，续读时重放到偏移，不解压到磁盘。
- cursor 外壳带校验和与状态结构指纹（由状态 Go 类型反射得出），结构变化自动使旧 cursor 失效并重置，不靠手工版本号；只改字段含义属于语义变化，递增 `ParserVersion`。状态类型归 provider，内嵌 `linefile.Checkpoint`；`Checkpoint` 记下写它的来源路径，所以 provider 的状态不必再存会话身份或任何由路径决定的值，也不存当前行偏移这类临时值：它们作为参数传给处理函数。
- `linefile.Parse` 驱动 `Machine`（`Start`、`Resume`、`Line`、`Identity`，可选 `Finisher`）。`Start` 只在没有 cursor 时调用，续读只用 cursor 里的状态，所以 `Start` 读到的旁路文件（如 Kimi 的 `state.json`）坏了不会连累已在续读的来源。`Line` 收到 `linefile.Location`：来源、行偏移，以及用同一解码器读回本来源更早一行的 `LineAt`，所以 machine 不需要知道自己的解码器。cursor 的校验和、结构指纹、来源路径或位置不符，或 `Resume` 判定状态不自洽，即 `Reset`；`Resume` 只检查状态内部是否自洽；`Line` 报错时记以偏移为键的 `bad_record`；没有新行时原样返回 cursor。
- `linefile.Identify` 在有界前缀上（原始 `1 MiB + 1` 字节、解码后 64 条记录与 1 MiB）把行交给同一个 `Line`，`Identity` 确定即停；到上限仍未确定时用状态里已有的会话。决定归属的记录落在上限之外时探测与解析会不同，写入前的校验报为冲突。

### 文件布局（`provider/filesource`）

- `Layout` 提供 `Detect`、`Inventory`、`Route`、`Stat`，provider 嵌入它并只声明路径规则：`Watch`（存在即已安装，也是唯一的监听根）、`DataDir`、`Roots`、`Match`/`Files`（相对路径 → 来源种类）、`Sources`（种类 → 来源）。
- `Layout` 内部的路径分类是路径到种类的唯一解释（对外经 `KindOf`），只认 `Sources` 里登记过的种类；`Inventory`、`Route`、`Stat` 共用它，三者因此一致。指纹由大小与修改时间编码；`Route` 从不报 `Rescan`。
- `Sources` 是每种来源唯一的登记处，每项是 `filesource.Source{Mode, Parser}`：`Mode` 缺省为 `Incremental`；`Parser` 是一个 `linefile.Source`，行文件用 `linefile.NewSource(machine, linefile.Options{Decoder, Catalog})`，一种来源一个解码方式（压缩与不压缩的分成两种），整文件读取的 `Annotation` 来源用 `filesource.WholeFile`。`Layout` 据此统一实现 `Parse`（先查 ctx，不认得的 ref 报 `ErrBroken`）、`Identify`（`Annotation` 与不认得的 ref 报 `ErrProjectUnknown`，其余错误包装为 `project metadata`）、`CatalogFor` 与 `Catalogs`，provider 不再各写一遍。需要特殊处理的方法由 provider 覆盖（如 Kimi 的 `Identify`），用多个 `Layout` 的 provider 自己选出 ref 所属的那个再委托（如 Grok Build）。
- `Layout` 依赖 `linefile.Source`，所以分层规则允许 `filesource` 导入 `linefile`。

### 记录目录

- 行格式的 provider 实现可选接口 `linefile.Cataloged`（`Catalogs()`、`CatalogFor(ref)`），保护层透传它。它是唯一的可选接口，不再新增：保护层要为每种可选接口组合各写一种包装，新能力放进 `Info` 或 `Provider`。
- 目录声明每种记录类型处理或忽略（`<父>/*` 只覆盖直接下一级，只能用于忽略），`Kind` 复用解析器的取类型函数。
- 目录外的类型记 `unknown_record`（键 `kind:<类型>`）；载荷内未登记的值（内容块类型、结束原因等）用 `linefile.Unknown` 记同样的诊断；行类型由 `Catalog.Check` 对照目录后同样交给它。两者文案相同，一批内每种只记一次。

### 契约测试

- **`providertest.Suite`** 是文件型 provider 唯一的测试入口：`Contract` 跑 `RunFile`，`Golden` 逐个比对 `testdata/<Name>.golden.json`，`Coverage`（缺省同 `Contract`）跑采集覆盖，`Catalog` 跑记录目录检查；provider 声明了记录目录却没给 `Catalog`（或反之）时直接失败。`Fixture` 读 `testdata/<名字>.jsonl`，`WriteHome` 建临时 home。`archtest` 要求嵌入 `filesource.Layout` 的 provider 跑 `Suite`。
- **`providertest.RunFile`** 检查上述 `Parse` 规则与诊断、`Inventory`/`Route`/`Stat` 一致、`Identify` 与完整解析一致、轮次 `End` 只按 `open` → `unknown` → 终态前进、压缩前后入库相同、只读冻结 home，以及快照不变量（不填 `RepoID`、时间有序、正文不长于字节数、工具关联指向同一轮的结果）。完整清单是 `internal/provider/providertest/runfile.go` 的 `fileChecks` 表，每项一个具名检查函数。损坏的 cursor 由确定性的变异集检查，不另设模糊测试：cursor 外壳带校验和，变异到不了 provider 的状态。
- **编码样例**：样例的 `Files` 是明文；只有编码格式的来源设置 `FileCase.Encode`，截断、改写与消融都作用在明文上再编码。逐字节截断编码后文件的情况由 provider 自己测试。
- **采集覆盖**：`provider.Fields` 的每个字段声明 `Captured`、`Absent`（格式里没有）或 `Missing`（格式里有或可能有，尚未采集）。`providertest.Coverage` 检查已采集的字段有样例产出、其余没有。样例分不出 `Absent` 与 `Missing`，这一区分来自真实数据的核实，写在各 agent 的“采集覆盖”里，`provider/all` 的测试要求每个都在那里点名；汇总见[采集覆盖矩阵](#采集覆盖矩阵)。
- **记录目录**：`providertest.Catalog` 检查样例里的类型都已登记、每个处理类型都有样例，并逐类型消融（换成等长空对象）：处理类型至少改变一个样例的结果，忽略类型从不改变。`provider/all` 的测试要求每个忽略类型在该 agent 一节点名并写明原因。

## 新增 agent

| 步骤 | 内容 | 由谁检查 |
|---|---|---|
| 1. 包 | `internal/provider/<agent>/`，文件约定见 [architecture.md](architecture.md#包内划分) | `TestProviderPackagesRunTheSuiteAndPlaceDeclarations` |
| 2. 测试 | 脱敏样例放 `testdata/`，跑 `providertest.Suite`，再写手写语义断言；`go test ./internal/provider/<agent> -update` 生成 golden | `TestProviderPackagesRunTheSuiteAndPlaceDeclarations`、`Suite` 自身 |
| 3. 登记 | `provider/all` 的 `registered`，加进 `archtest` 的 `provider/all` 规则；需要外部依赖的加进 `all.Deps` | `TestLayering`、`TestProviderDocCoverageMatrixMatchesDeclaredCoverage` |
| 4. 文档 | 本文加一节 `## <DisplayName>`：读哪些文件、身份规则、坑、记录目录（每个忽略类型写原因）、采集覆盖（每个 `Absent`、`Missing` 点名）；按测试输出更新覆盖矩阵 | `provider/all` 的文档测试 |
| 5. 界面 | 名称来自 `Info().DisplayName`，不改前端；有可核实的官方图标时加进 `AgentIcon` 并在 `THIRD_PARTY_NOTICES.md` 记录来源 | — |
| 6. 核实 | 用 `make dev-census` 在真实数据上找 `unknown`，逐个登记 | 人工 |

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
| `attachment.image` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `attachment.document` | — | ✓ | ✓ | — | ✓ | ○ |
| `attachment.file` | ○ | ○ | ✓ | — | ✓ | ○ |

## 诊断分类

| Code | 含义 |
|---|---|
| `bad_record` | 完整的一行不能解码为该格式的记录 |
| `unknown_record` | 记录类型不在 provider 的记录目录里（既未处理也未登记为忽略） |
| `bad_attachment` | 附件块缺少来源、内联数据无效，或引用的副本不在、与摘要不符，未备份 |
| `unsupported_attachment` | 附件来源既不是内联数据也不是 agent 保存的副本（如外部 URL 或路径），未备份 |
| `identity_conflict` | 同一输入的身份字段互相矛盾，未合并 |

诊断以（来源, Key）识别，存储保留首次出现的一条，见 [store.md](store.md)。

## Claude Code

字段映射、轮次划分与条目分类以 `internal/provider/claudecode/` 的实现、语义断言与 golden 为准；本节只记读哪些文件、身份规则、坑与缺口。

**文件与身份**
- 主会话 `~/.claude/projects/<编码后的 cwd>/<会话ID>.jsonl`，子 agent `<父会话ID>/subagents/agent-<agentID>.jsonl`；只发现这两种路径，不读 `.meta.json` 与 `custom-title.json`。
- 主会话键取文件名而不是记录的 `sessionId`：恢复的会话写到新文件时沿用原 `sessionId`，按它取键会互相覆盖。子会话键为 `<父会话ID>/agent-<agentID>`（子文件的 `sessionId` 实际是父 ID）。
- 会话工作目录固定取第一条参与解析的记录：会话中途 `cd` 会改变记录的 `cwd`，否则归属会在采集中途变化。
- 已知遗留：在另一目录恢复会话时，可能在新项目目录下写入同名文件，两者共用一个键而互相覆盖。未见过这种文件、无法核实副本内容，所以暂不处理；出现时先跑 `make dev-claude-audit MODE=duplicates`（[dev.md](dev.md#命令)）：新文件以旧文件全部记录开头且旧文件不再增长，就在发现阶段只留新文件，否则报归属冲突。

**解析的坑**
- 许多 `user` 记录不是用户输入（工具结果、`isMeta`、注入、系统提醒、命令输出、任务通知等），只有真实文本、图片或文档开轮次。
- 主文件排除 `isSidechain`，子文件接受自己的 sidechain 输入：全局排除会丢失子 agent 轮次。
- 响应按 `message.id` 固定存储轮次，工具结果固定到调用轮次；`parentUuid` 只决定后续新响应的输入上下文，迟到的旧块不搬轮次。所有记录先解码公共头（type、uuid、parentUuid、isSidechain）再解释载荷，所以被忽略或未知的记录仍连接父链。
- 排队投递（`attachment/queued_command`）与普通输入经 `source_uuid`、`delivery_id`、`promptId` 关联为同一逻辑输入，不按文本去重；身份矛盾记 `identity_conflict`。轮次序号按首次有效输入的文件顺序产生，不按排队时间回插，否则主键会随批次边界变化。
- 分块重复携带的 `message.usage` 以最后一条覆盖，不累加。
- cursor 只存身份与待关联信息，不存正文；查找表不按轮次回收：真实数据里常有回溯几十轮的查找，回收会丢关联。cursor 成为瓶颈时按内容压缩。

**记录目录**
- 处理 `user`、`assistant`、`system`、`custom-title`、`attachment/queued_command`。
- 忽略 `attachment/*`（提示、日期等注入），以及不含会话正文的元数据与状态记录：`agent-name`、`api-request`、`api-request-blob`、`api-request-shape`、`atis-latch`、`cost-state`、`file-history-delta`、`file-history-snapshot`、`last-prompt`、`mode`、`pr-link`、`queue-operation`、`relocated`、`tools-used`、`worktree-state`。消融若因公共头误判，需改为保留公共头的替换。

**采集覆盖**
- 格式里没有：`session.repo`（无 remote URL）、`turn.error`（没有表示轮次以错误结束的记录）。
- 未采集 `attachment.file`：`@文件` 附件所见都是压缩后自动重读的文件，对应不到哪次用户 `@`。
- 未采集 `usage.cost`：`cost-state` 是会话累计还是逐响应费用尚未核实。
- 未采集 `tool.duration`：`toolUseResult` 里的耗时字段与单位尚未核实。

## Codex

核实于 CLI 0.118–0.167。映射细节以 `internal/provider/codex/` 为准。

**文件与身份**
- 正在写的会话 `~/.codex/sessions/YYYY/MM/DD/rollout-<时间>-<id>.jsonl` 只追加；结束后压缩为同名 `.jsonl.zst`（`archived_sessions/` 下全是压缩文件），路径随之改变，压缩后不再变化。单行可达数 MB。
- 一个 rollout 文件一个会话，键取文件名末尾的线程 ID。分叉文件先写自己的头部再写父头部副本，所以元数据取 `id` 与文件名相同的 `session_meta`。恢复文件与原会话没有关联字段，作为独立会话保存。
- 标题在 `~/.codex/session_index.jsonl`，是 `Annotation` 单元（同一会话以最后一行为准）。

**解析的坑**
- 轮次按 `turn_id` 路由，迟到事件归回原轮；评审模式的 `turn_id` 没有 `task_started`，单独成一轮并一直为 `open`。
- 条目只取 `event_msg/item_completed` 一套流；`response_item` 是模型原始输入输出，混有注入上下文，两套同取会重复。
- 用户图片不在 `UserMessage` 里（`local_image` 指向已删除的剪贴板文件），而在之前 `response_item` 的 `input_image` data URL 里；cursor 只存这条消息的偏移（`PendingImagesAt`），不存图片字节，避免单张 5 MiB 的图片进 cursor。同一次 `Parse` 内直接用已解码的图片；跨批恢复后用 `Location.LineAt` 回读那一行，`.zst` 要从头解压，但只在批次边界恰好落在消息与完成事件之间时发生。
- 工具输出图片按 `call_id` 挂到工具结果；`McpToolCall` 的完成事件总在输出前几行，所以 cursor 只留最近 8 个结果。
- 用量：有 `token_usage_record` 的会话只用它，否则用 `token_count`；两者不能合并（`token_count` 会漏报响应）。`token_count` 的累计值不能用来核对：分叉或接续的会话带着继承的累计值。
- 已知缺口：`exec`、`view_image`、`wait` 等没有完成事件的工具不采集，其图片也不备份；要支持需先证明从 `response_item` 补建不会与事件流重复。

**记录目录**
- 按“顶层类型 / `payload.type` / `item.type`”登记。
- 忽略：`event_msg/*`（流式过程或 `item_completed` 的副本）；`response_item/*`（原始输入输出）；`event_msg/item_completed/SubAgentActivity`（结构未核实，子 agent 在自己的文件里采集）；`compacted`（加密压缩块，压缩条目取自 `ContextCompaction`）；`world_state`、`inter_agent_communication_metadata`、`thread_settings_applied`（不含正文）。
- `item_completed` 还有未登记的条目类型，以 `unknown_record` 出现，按诊断逐个核实后登记。

**采集覆盖**
- 格式里没有：`usage.cost`（只有 token 数）、`attachment.document`（没有文档输入）。
- 未采集 `attachment.file`：`local_image` 只是已删除的剪贴板路径；`~/.codex/attachments` 的粘贴文件没有被会话引用。

## OpenCode

核实于 2.3.0 与 2.4.3（`make dev-opencode-audit`），格式仍在迁移；映射细节以 `internal/provider/opencode/` 为准。

**文件与身份**
- `~/.local/share/opencode/opencode.db`（SQLite WAL）。不读 `XDG_DATA_HOME`：provider 不读环境变量。`Detect` 不给版本：版本在会话行里，取它要读库快照。
- 只读 `session_v2`、`session_message`、`session_part` 三张表；同库的 `credential`、`account` 等表**不读**。
- 每个会话一个 `Replace` 单元，会话行消失即来源消失。指纹由会话的 `time_updated` 加消息、part 各自的行数、最大 `time_updated` 与 `time_updated - time_created` 之和组成：只看最大值时，会话行时间晚于 part 的原地更新会掩盖这次更新。行被改写却不更新 `time_updated` 时发现不了。
- 库文件或 `-wal` 的事件报 `Rescan`，`-shm` 与日志不触发。

**只读读取方式**
- 用快照：只读打开 WAL 库也会写 `-shm`，违反只读；`immutable=1` 不写文件，但读不到尚未检查点的 WAL 内容。
- `internal/snapshot` 用 `os.Open` 复制库与 `-wal`，复制前后比较大小与修改时间，不一致就重试（最多 `snapshot.Attempts` 次，之后按暂时不可读处理）。来源未变时复用快照，旧快照在最后一个使用者释放后删除。
- 每个进程一个子目录，正常退出时删除。崩溃留下的子目录在没有 asx 进程运行时可手动删除；自动清理需要判断目录是否属于在运行的进程，现在不做。
- opencode 只打开快照（`query_only`），是 `archtest` 里唯一允许导入 `database/sql` 与驱动的 provider 包；出现第二个数据库型 agent 时再抽公共包。快照目录由 `app` 注入。
- `providertest.RunFile` 只适用文件型来源；opencode 在包内对手写的小库检查同等契约（清单、路由与 `Stat` 一致，原地更新与删除改变指纹，读到仍在 WAL 里的行，只读运行）。

**解析的坑**
- 助手正文可能在 `data.content[]` 也可能在 part 里，两者都有时都保留，不按文本去重。
- `tokens.reasoning` 是否已含在 `output` 里未核实，不另记。

**采集覆盖**
- 未采集 `session.branch`、`session.repo`：`project` 表有版本控制信息，与会话的对应关系尚未核实。
- 未采集 `turn.interrupted`：只见过 `succeeded`、`failed` 两种 `outcome`。
- 未采集 `item.compaction`：会话有 `time_compacting` 列，但未见过压缩记录。
- 未采集 `tool.duration`：part 的 `time.ran` 与 `time.completed` 的含义尚未核实。
- 未采集 `usage.cost`：`cost` 的单位与是否逐响应计费尚未核实。
- 用户消息的 `files[]` 里 `source.type` 为 `inline` 的图片，`data` 是不带 `data:` 前缀的 base64，挂在该用户消息上。其他来源类型与非图片的媒体类型未见过，记 `unsupported_attachment`。库里另有 `blob`/`blob_ref` 表（hash、mime、data），所见为空，出现后再按引用读取。
- 用户消息的 `metadata.attachments[]`（`name`、`mime`、`path`，正文里另有一行 `Attached file: …`）是用户从本机附上的文件，记为引用型附件。

## Grok Build

Cursor 改名后的应用（3.34 起，安装包仍是 `Cursor.app`），核实于改名前后的两个数据目录；映射细节以 `internal/provider/grokbuild/` 为准。

**文件与身份**
- 新版 `~/.grok/agent-host-daemon/projects/<编码后的目录>/agent-transcripts/<会话ID>/<会话ID>.jsonl`；改名前 `~/.cursor/projects/` 下同样结构，子 agent 在 `…/<父会话ID>/subagents/<会话ID>.jsonl`。两个目录格式相同，由同一个 provider 读取，各用一个 `filesource.Layout`：共同上级只有 home，不能用一个监听目录。
- 改名时旧会话被复制到新目录且 ID 不变，部分被重新生成、内容与旧文件不同，所以同一主会话两边都有时只读新目录：清单去掉旧文件，旧文件 `Stat` 报不存在以移除已采集的旧来源，新文件的事件同时路由旧文件。按 ID 查另一边要列出项目目录，所以只对主会话做；子 agent 只在旧目录。
- 不读旧版 IDE 库 `~/Library/Application Support/Cursor/User/globalStorage/state.vscdb`（可达数 GB，快照每次要复制整个库）与 cursor-agent CLI 的 `~/.cursor/chats/*/*/store.db`（格式未核实）。
- 标题取新目录的 `sessions/<会话ID>/meta.json`，是 `Annotation` 单元；因此新目录的监听点是 `~/.grok/agent-host-daemon`。迁移来的旧会话也有 `meta.json`，没迁移对话记录的旧会话同样能拿到标题。
- 工作目录不在记录里，项目目录名是有损编码（`/a/b-c` 与 `/a/b/c` 同名）。从助手 `tool_use` 参数的绝对路径里找编码后恰好等于目录名的上级目录，同一条记录里唯一才采用；只看记录、不探测文件系统，结果不随磁盘变化。之后得出另一目录记 `identity_conflict`。找不到时归属未知（没打开文件夹的窗口、会话里没有绝对路径）。子 agent 经父会话归属。
- `meta.json` 的 `workspacePaths` 不用作工作目录：归属要在对话记录里确定，用它要让归属读第二个文件；它与目录名偶有不同，原因未核实。

**解析的坑**
- 记录没有 ID、时间戳、模型与用量。轮次开始时间取用户正文里的 `<timestamp>`，按括号里的偏移换算为 UTC，只精确到分钟。
- 较早的文件没有 `turn_ended`，部分文件只在部分轮次后写它，这些轮次只能记 `unknown`。
- 正文只由 `<标签>…</标签>` 块组成、没有 `<user_query>` 的 `user` 记录是注入的上下文，不开轮次。
- 记录里没有工具结果，调用都没有结果条目。
- 已知缺口：被中断的轮次不写进对话记录，只在 `sessions/<会话ID>/session.sqlite`（WAL）里，所以中断的输入与已输出的部分都采集不到。这个库是键值表 `cursorDiskKV`：消息是按 sha256 寻址的 JSON 块（`role` 与 `content[]`，含推理、工具调用与结果、图片），顺序与轮次由 protobuf 结构块和 `agentHost:turns:*`、`agentHost:prompt:*` 键串起来。暂不读：要像 OpenCode 一样走库快照，并先核实 protobuf 结构块怎样给出消息顺序。改读它后对话记录可以不再读，工具结果、推理与中断轮次一并补上。

**记录目录**
- 处理 `user`、`assistant`、`turn_ended`，没有忽略的记录种类。

**采集覆盖**
- 格式里没有：`session.repo`、`session.version`、`turn.native_id`、`turn.model`、`turn.ended_at`、`item.reasoning`、`item.compaction`、`tool.result`、`tool.ok`、`tool.duration`、`usage.tokens`、`usage.cache_read`、`usage.cache_write`、`usage.cost`。
- 用户图片：`<user_query>` 所在的输入里带 `<image_files>`，按行列出 agent 保存的副本 `projects/<项目目录>/assets/<文件>`，多数在本会话的项目目录，旧目录的 `empty-window` 会话也指向其他项目。新旧两个项目根下的这类路径都映射到 provider 自己的根读取，媒体类型按扩展名；其他路径不跟随。
- 不在任何项目 `assets/` 下的路径记为引用型图片。
- 格式里没有：`attachment.document`、`attachment.file`（只有图片输入；文档输入所在的轮次见上文已知缺口）。
- 未采集 `session.branch`：`SetActiveBranch` 工具的 `branchName` 是 agent 切换的分支，未必是会话所在分支，需先核实两者关系。

## Kimi

核实于 Kimi 桌面版 3.2.31 内嵌的 Kimi Code 运行（协议 1.4 与 1.5）；映射细节以 `internal/provider/kimi/` 为准。独立的 Kimi Code CLI 数据目录未核实，所以不读。

**文件与身份**
- 数据目录 `~/Library/Application Support/kimi-desktop/daimon-share/daimon/runtime/kimi-code/home/`，会话在 `sessions/<项目目录>/<会话ID>/`：`agents/main/wire.jsonl` 是只追加的事件记录，`state.json` 是会被整体重写的会话状态。会话键取对话目录名（`conv-…`）。
- 只读 `agents/main`：未见过其他 agent 目录。`tasks/`、`logs/`、`notify/`、`presence/` 与 `session_index.jsonl`、`projects.json` 不读；会话的 `media/` 与 `kimi-desktop/message-queue-assets/` 只在取附件时按引用读（见下文采集覆盖）。
- 工作目录取同一会话目录 `state.json` 的 `workDir`（旧格式 `cwd`），读不到时归属未知。不用共享索引 `session_index.jsonl`：那会让每个会话依赖另一个文件。
- `ctitle-…` 目录是 Kimi 为对话生成标题的后台运行（`custom.runId` 等于所属对话的 `custom.conversationKey`），不是来源单元，只作为对话标题的依赖读取。

**标题**
- 对话的 `state.json` 是 `Annotation` 单元，是该对话标题唯一的写入者。`isCustomTitle` 为真时直接用 `title`（按字段名推断，未见过改名样本）；为假时 `title` 只是首条输入的截断，改用匹配的标题运行生成的文字，多个匹配取最晚的。
- 对话单元的指纹加上同一项目目录所有标题运行两个文件的大小与修改时间，标题运行的事件也路由到同目录所有对话；所以标题随标题运行的出现顺序与 `conversationKey` 的变化更新。标题运行很少写入，同目录对话随之重读的代价可接受。
- 不检查 `conversationKey` 在对话之间是否唯一：检查要让每个对话读同目录所有对话的状态。
- `providertest.RunFile` 要求样例的每个文件都是单元，所以契约测试只用不含标题运行的样例，标题依赖由包内测试检查。

**解析的坑**
- 1.5 协议顶层记录也带 `turnId`，但它是整数计数，与循环事件里的字符串 `turnId` 不同；轮次原生 ID 取后者。
- Kimi 桌面版在每条输入开头注入一行 `<meta awareness="…" timestamp="…" />`，在附件后追加 `<attachment>{…}</attachment>`，都不是用户写的：去掉开头的这一行与这些标签（见采集覆盖）。
- 结果只在调用所在轮次等待，跨轮的结果丢弃。

**记录目录**
- 处理 `turn.prompt`、`turn.steer`、`turn.cancel`、`turn.ended`、`llm.request` 与四种循环事件。
- 忽略不含会话正文或是副本的记录：`context.append_loop_event/step.begin`、`context.append_message`（发给模型的上下文副本，混有注入内容）、`usage.record`（`step.end` 用量的副本）、`prompt.completed`（`turn.ended` 的副本）、`metadata`、`config.update`、`permission.set_mode`、`tools.register_user_tool`、`tools.set_active_tools`、`tools.update_store`、`tools.settled`、`tool_select.initialized`、`llm.tools_snapshot`、`changeNotifier.snapshot`、`profile.bind`、`environment.set_binding`、`token_counting.measured`、`token_counting.turn_recorded`、`daimon.conversation.inlineUi.versions`。

**采集覆盖**
- 格式里没有：`session.branch`、`session.repo`、`session.version`、`usage.cost`。
- 未采集 `session.parent`：未见过子 agent 记录。
- 未采集 `turn.error`：只见过完成与取消。
- 未采集 `item.compaction`：未见过压缩事件。
- 未采集 `tool.duration`：耗时语义（排队、审批）未核实。
- 用户附件：桌面版把它写进输入正文 `<attachment>{"type":"image","name","path","size"}</attachment>`，`type` 为 `image` 且 `path` 指向 `kimi-desktop/message-queue-assets/` 下的排队副本时，按其相对路径在 provider 自己的 `kimi-desktop` 目录下读取；其余图片与 `type` 为 `file` 的附件（如下载目录里的文档）记为引用型附件，大小取 `size`。排队副本旁有 `retiredAt` 标记，会被回收，回收后重建时记 `bad_attachment`。标签与开头的 `<meta …/>` 一样是桌面版注入的，从正文里去掉。
- 工具结果图片：`ReadMediaFile` 等工具输出里的 `image_url` 是 `kimi-file://<id>`，对应会话目录的 `media/<id>.<扩展名>`，类型与名称取 `media/meta/<id>.json`。会话媒体随会话保存。

## DeepSeek Harness

核实于 DeepSeek Harness 桌面版 0.3.0-rc.1（日志版本 4）；映射细节以 `internal/provider/deepseek/` 为准。

**文件与身份**
- 会话在 `~/.dsh/sessions/<编码后的工作目录>/session-<UUID>/session.v4.jsonl.zstd`。应用可以用 `DSH_HOME` 改数据目录，只读默认位置：桌面应用的环境变量从这里拿不准。`session.lock`、`~/.dsh/storages/`、`profiles/` 不读。
- 日志是 zstd 压缩的 JSONL，每次追加写一个独立帧；按解压后的字节流续读（`linefile.Zstd`），最后一帧写到一半时按流结束处理，等下次再读。
- 会话键取目录名，与首行 `session` 记录的 `id` 不同时记 `identity_conflict`。工作目录取首行的 `cwd`，不用有损编码的目录名。

**解析的坑**
- `user/message` 只有 `source.kind` 为 `user` 的是用户输入，其他来源是注入的上下文。
- 工具耗时只有后台作业（如 bash）有，取自 `job/settled`；其他调用耗时未知。
- `inputTokens` 不含缓存。助手消息的 `source.model` 与请求头的模型不同时以前者为准。

**记录目录**
- 忽略不含会话正文或是副本的记录：`system/message`（系统提示词）、`agent/inbox/spliced`（输入排队的副本）、`job/registered`（`job/settled` 已带起止时间）、`step/start`、`step/end`、`request/context`、`model/selection`（随后的 `request/header` 带同一模型）、`assistant/attempt`（流式尝试，成功时有 `assistant/message`）、`session/title-llm-request`、`session/end-seed`、`session-log-deepseek/delivery-accepted`、`permission/preset`、`sandbox/mode`、`approval/policy`。

**采集覆盖**
- 格式里没有：`session.branch`、`session.repo`、`session.version`、`usage.cost`。
- 未采集 `session.parent`：会话头有 `delegationDepth`，所见都是 0，子会话怎样指向父会话未知。
- 未采集 `turn.interrupted`：未见过中断的轮次，出现时按未知结束原因诊断。
- 未采集 `item.compaction`：未见过压缩记录。
- 用户图片：`user/message` 的 `content[]` 里 `type` 为 `image`，`attachment.attachmentId` 为 `sha256:<十六进制>`，内容在 `~/.dsh/attachments/v1/objects/<前两位>/<摘要>`，读取时校验摘要。同一图片也出现在 `agent/inbox/spliced` 等副本里，只从 `user/message` 取。
- 未采集 `attachment.document`、`attachment.file`：附上的本机文件只以正文里的 `@"<路径>"` 出现，与手写的 `@` 提及无法区分。
