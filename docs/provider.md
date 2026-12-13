# 各 agent 原始数据

接口以 `internal/provider/provider.go` 为准；文件型 provider 的行为契约以 `providertest.RunFile` 为准，OpenCode 的契约在实现时补充。本文先写所有 provider 共同遵守的接口语义，再记各 agent 的格式事实（来自本机：Claude Code 当前版本、Codex CLI 0.157.1）；格式变化以各 provider 的测试样例为准。

## 接口语义

**`provider.Provider`**
- 由五个角色接口组成，每个 provider 都要全部实现：`Identity`（`Info`）、`Locator`（`Detect`、`WatchRoots`、`Discover`、`SourceFor`）、`Changes`（`Fingerprint`）、`Owner`（`DescribeProject`）、`Parser`（`Parse`）。消费方只依赖用到的角色：`projects.Source` 是 `Identity`、`Locator`、`Changes`、`Owner`，其解析入口只收 `Parser`；`capture` 持有完整 `Provider`，因为它把同一个 provider 交给范围与解析两边。
- 只读：解析 agent 数据为统一模型，不写、不调用 agent 程序。
- panic 不会让进程退出：`provider/all` 交出的每个 provider 都经过保护层，返回错误的方法里发生的 panic 变成该方法的错误（含 agent 与方法名），按普通错误处理（解析时即来源错误）。`Info` 与 `SourceFor` 没有错误返回值，不受保护，实现不能 panic。
- `Info` 给出 agent 标识、展示名、解析器版本与采集覆盖（`Coverage`），取值固定；`asx status` 输出展示名（`display_name`），它的四个能力布尔值由覆盖推导（`turn.model`、`usage.tokens`、`session.branch`、`session.parent` 是否为已采集）。`provider/all` 的测试要求已登记的 agent 互不重复、展示名非空、解析器版本至少为 1。
- **采集覆盖**：`provider.Fields` 列出统一模型中可能缺失的每个字段，每个 provider 对每个字段声明 `Captured`（已采集）、`Absent`（格式里没有）或 `Missing`（格式里有或可能有，尚未采集）。`providertest.Coverage` 对该 provider 全部样例的合集检查：声明已采集的字段至少有一个样例产出，未声明已采集的字段没有样例产出；`provider/all` 的测试要求每个字段都有声明，且每个 `Missing` 字段在该 agent 一节的“采集覆盖”里写明原因。样例不能区分 `Absent` 与 `Missing`，这一区分依据真实数据的核实，写在各 agent 一节。
- **归属与解析一致**：`providertest.RunFile` 对每个样例建一个选中根目录的 `projects.Manager`，每个来源依次 `Admit`、`Parse`、`Apply`；`Apply` 报 `ErrConflict`（归属探测给出的会话或工作目录与解析结果不同）即失败。归属未知被排除的来源跳过。
- **记录目录**：行格式的 provider 实现可选接口 `linefile.Cataloged`：`Catalogs()`（列出用到的目录）与 `CatalogFor(ref)`（某个来源的目录与解码器，不适用的来源返回 false）。`provider/all` 的保护层只在被包装的 provider 实现它时透传它，统计和文档检查都经过保护层，没有这两个方法的 provider（如数据库型）跳过。目录声明每种记录类型是处理还是忽略（`<父>/*` 通配只覆盖直接下一级，只能用于忽略），解析器把解码时已得到的类型交给 `Catalog.Report`，目录外的类型以 `kind:<类型>` 为键记 `unknown_record`；目录的 `Kind` 函数（统计与样例检查用）复用解析器同一个取类型函数，不另写一份。`providertest.Catalog` 对全部样例检查：样例里的每种类型都已登记（刻意测试未知类型的列在 `Unknown` 里，且必须真的报出诊断），每个处理类型至少出现在一个样例里；再逐个类型做消融：把该类型的行替换为等长的空对象后重新解析，处理类型至少在一个样例里改变结果，忽略类型在任何样例里都不改变结果（替换行产生的 `bad_record` 不计）。Claude Code 的忽略记录仍贡献父链公共头（见下文），现有样例里去掉它们不改变结果；若将来某个样例因此不通过，说明父链确实依赖它，届时给消融提供保留公共头的替换方式。`provider/all` 的测试要求每个忽略类型都在该 agent 一节里点名并写明原因；`archtest` 要求调用 `RunFile` 的 provider 测试也调用 `providertest.Coverage`，有 `CatalogFor` 的也调用 `providertest.Catalog`。
- **组装规则**：条目、工具调用、附件与记录时间经 `assemble` 构造，规则只有一处：RFC 3339 时间转为 UTC 并截到毫秒（`assemble.Time`，解析失败为未知）；工具调用与结果的正文截断到 64 KiB（`assemble.ToolTextLimit`），其他条目正文完整保存；`Bytes` 是截断前长度加上只计长度的隐藏内容（加密推理、`redacted_thinking`）；空正文只有用户消息保留空串，其余为空；工具参数摘要截断到 512 字节（`ArgSummaryLimit`）；调用登记在所在轮次的 `assemble.Turn` 里等待结果，结果到达时写入 `ResultItemSeq`、`OK` 和可选耗时；附件缺媒体类型时记为 `application/octet-stream`，超过 `model.MaxAttachmentBytes` 只记大小不存内容。轮次如何划分、哪条记录成为哪种条目仍由各 provider 决定。
- **轮次结束只前进**：同一轮次在先后批次里的 `End` 只能按 `open` → `unknown` → 终态（`completed`、`interrupted`、`error`）前进，终态确定后不再改变，`EndedAt` 设置后不再清空。`providertest.RunFile` 逐条记录解析并检查每次变化。
- **快照不变量**（`providertest.RunFile` 对每个样例检查，与覆盖声明无关）：provider 不填 `RepoID`；会话的最后活跃时间不早于开始时间；条目正文不长于记录的字节数，正文短于字节数只允许出现在工具条目（截断）和推理条目（隐藏或加密内容只计长度）；工具调用有名称，`ResultItemSeq` 指向同一轮里的工具结果条目。时间可以未知：格式缺时间戳时保持为空，不作为不变量。
- `Detect` 读取记录里的版本，不调用 agent；没装不是错误。空安装仍算已安装，有会话文件前版本可能未知。
- `Info().ParserVersion` 在解析语义变化时递增（同样的输入会得到不同的结果），引擎随之重建该 agent 的来源。cursor 内状态的结构变化不需要递增：见下文 cursor 外壳。
- `Parse` 从 cursor（nil 为开头）读一批完整记录。返回错误表示暂时不可读，调用方之后重试；来源本身不能解析（不属于该 provider、结构损坏）时返回包装 `provider.ErrBroken` 的错误，引擎在来源变化前不再重试。数据中的坏记录不是错误，记为诊断。`MaxBytes` 是每批的软上限，至少一条记录，`<= 0` 不限。`More` 表示还有完整记录，用 `Next` 继续调用；`Reset` 表示 cursor 不再适合这个来源，此时其他字段都不设置。每次调用都满足：`Reset` 单独出现，`More` 要求 cursor 前进（`providertest` 每次调用都检查）。
- 每批只带每个会话和轮次的最终状态：批次按主键整条替换，同一批里较早的副本只是多余写入。`linefile.Parse` 在收尾之后调用 `linefile.Compact`，每个主键只留最后一份；诊断不动，因为存储对诊断是先到者胜。`providertest` 用含重复的批次检查压缩前后入库结果相同。
- 批次里每条诊断的 `Source` 都是被解析的这个来源：`projects.Manager.Apply` 把其他来源（包括空来源）的诊断当作归属冲突拒绝整批，来源因此反复失败。`providertest` 每次调用都检查。
- 每条诊断带 `model.DiagnosticCode` 分类，取值见下方[诊断分类](#诊断分类)；`providertest` 拒绝空的或未登记的分类。

**项目归属（`provider.Owner`）**
- 必须实现：生产中按项目采集，归属未知的来源不采集。`providertest.RunFile` 对每个来源调用 `DescribeProject`，只接受成功或 `ErrProjectUnknown`。
- `SourceProject` 描述来源归属，不产生采集数据；元数据来源包含共享事实，按会话身份过滤。
- 文件型 provider 用 `linefile.Probe` 做有界探测（见下文文件型续读）：最多读 64 条完整记录、1 MiB 解码后输入。超限、残缺和缺失的元数据保持未知（`ErrProjectUnknown`），不退回到“全部项目”。
- `ErrProjectUnknown` 表示有界的元数据检查无法确定来源的项目；它从不等于允许无限制解析该来源。

**附件**
- 每个 agent 的附件按它自己的格式处理：会话文件里内联的内容（base64 图片、文档）解码后随条目写入 `model.Attachment`，挂在出现它的条目上（`TurnSeq`、`ItemSeq`、条目内 `Index`）。会话文件只给出外部路径的附件，指向的文件不由 asx 管理，路径也可能已失效，所以不跟随读取。
- 单个附件超过 `model.MaxAttachmentBytes`（5 MiB）只记类型、名称和原始字节数，不存内容（`Data` 为 nil），阅读器显示“未采集”。上限防止库被少量大文件撑大；需要大附件时再按需从源文件读取。
- 不能解码的内联附件记一条诊断，不中断解析。附件不是正文：不进入搜索；`asx read` 与导出只按附件引用输出一行说明（类型、名称、媒体类型、大小、是否已存），不输出内容。

**文件型续读（`provider/linefile`）**
- 适用于只追加、按行分隔的 agent 文件，只用 `os.Open` 打开。
- `Position` 是最后一个完整行之后的字节偏移，加上文件前 `min(Offset, PrefixBytes)` 字节的 sha256；文件被重写或截断时据此发现，provider 重置而不是从过期偏移继续。超过 `PrefixBytes` 的部分只能靠长度发现截断。零值是文件开头；`Valid` 拒绝停在文件开头的非空 cursor。
- `Read` 按顺序对每个完整行调用回调并给出该行偏移；没有换行的末行留到下次追加。读满 `maxBytes` 的那一行之后停止（`<= 0` 不限），所以一批至少一行；行长度不限，回调不能保留行内容。读到底时探测下一行是否完整而不消费它，用于设置 `More`。读取错误是暂时的，调用方之后重试，不重新解析。
- `Decoder` 把原始文件转成偏移所指的字节流（如解压器）；此时偏移按解码后字节计，续读时重放到偏移而不是 seek，内存有界，不解压到磁盘。
- cursor 外壳带校验和与状态结构指纹：校验不符的 cursor 整体拒绝，不部分信任。外壳内状态类型归 provider，内嵌 `linefile.Checkpoint`（`Position`）。结构指纹由状态的 Go 类型反射得出（导出字段名、JSON 标签与类型，递归到 `assemble.Turn` 等嵌套类型；实现了 JSON 或文本编码的类型按类型名计），任何字段增删、改名或改类型都使旧 cursor 解码失败并重置，不需要手工维护版本号，也就不会因为忘记升版本而把旧状态读成零值。只改字段含义而不改结构属于解析语义变化，递增 `ParserVersion`。
- `linefile.Parse` 是文件型 `Parse` 的驱动，provider 只实现 `Machine` 的三步：`Start` 给出新来源的初始状态（来源不属于该 provider 时返回错误）；`Resume` 校验解码出的状态内容并恢复不进 cursor 的字段；`Line` 把一行并入状态和批次，行不能解码为记录时返回错误，驱动据此记一条以行偏移为键、错误文本为消息的 `bad_record`。需要在一批有进展时收尾的 provider 另实现可选的 `linefile.Finisher`。驱动负责其余步骤，包括收尾之后把本批每条诊断的 `Source` 设为被解析的来源（provider 不填），顺序固定：cursor 解码到全新的零值状态，再依次检查校验和与结构指纹、`Position.Valid`、`Resume`，任何一项不过都单独返回 `Reset`；没有新的完整行时原样返回传入的 cursor 和空批次，不收尾；否则写入新位置并编码。
- `linefile.Probe` 为归属探测打开文件：原始字节最多读 `1 MiB + 1`，可选 `Decoder`（`linefile.Zstd` 是 Codex 用的 zstd 解码器，单线程、解码窗口上限 128 MiB），再按上文项目归属的上限逐行交给探测回调。上限与读取机制属于行文件，`provider` 包只定义 `ErrProjectUnknown` 与 `SourceProject`；数据库型 provider 用自己的有界查询。

**文件布局（`provider/filesource`）**
- `Layout` 为文件型 provider 提供 `Detect`、`WatchRoots`、`Discover`、`SourceFor`、`Fingerprint`，provider 嵌入它并只声明路径规则。
- `Watch` 目录存在即视为已安装，也是唯一的监听根；`DataDir` 只用于展示与另存时的目录排除。`Version` 可选，只在已安装时对发现的来源调用，错误照常返回。
- 来源种类（`filesource.Kind`）：`Match` 返回相对路径是否是来源以及它的种类，`Files` 的每个固定文件自带种类。同一 provider 有多种来源（如 Codex 的会话文件与标题索引）时，每种来源一个 `linefile.Machine` 与一个 cursor 类型，`Parse`、`DescribeProject`、`CatalogFor` 按 `KindOf(ref)` 分派，不在状态机里分支。`KindOf` 只接受本 agent、路径已清理且 `Classify` 认得的来源，其余来源 `Parse` 报 `ErrBroken`。
- `Discover` 遍历 `Roots`，`Descend` 为假的目录整棵跳过，只接受普通文件（符号链接与特殊文件不算）且 `Match` 认得；`Files` 存在就加入。遍历途中消失的目录或文件忽略，其他错误返回；结果按路径排序。
- `Classify` 是路径到来源种类的唯一解释，`SourceFor` 与 `Discover` 都用它背后的同一个 `Match`：先清理路径，`Files` 精确匹配，否则取它相对某个根的路径（不能是根本身，不能越出根）再交给 `Match`；所以 `Discover` 找到的来源 `SourceFor` 一定接受。`Rel` 公开这一步，供 provider 从相对路径解释会话身份。
- `Fingerprint` 是文件大小与修改时间。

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

以下格式事实来自本机只读扫描的 13 个主文件和 5 个子 agent 文件，记录版本由文件提供，不调用 CLI。实现与语义断言见 `internal/provider/claudecode/`；增量契约见 `providertest.RunFile`。

**文件与身份**
- 主会话：`~/.claude/projects/<编码后的 cwd>/<会话ID>.jsonl`；子 agent：`<父会话ID>/subagents/agent-<agentID>.jsonl`。只发现这两种路径，不递归读取附件目录。
- 主会话键取文件名，不取记录的 `sessionId`：恢复或继续的会话写到新文件时仍沿用原 `sessionId`，按它取键会让后一个文件覆盖前一个文件的轮次（本机曾有 1 个会话如此）。同一个主文件的记录属于同一会话。已知遗留：在另一目录恢复会话时，Claude Code 可能在新项目目录下写入同名会话文件，两个文件共用一个键，行会互相覆盖并在两个来源间切换归属。暂不处理，因为本机当前没有这种文件，无法核实副本是否包含旧文件的完整历史，而处理方式取决于这一点。出现时先运行 `make dev-claude-audit MODE=duplicates`（[dev.md](dev.md#命令)）：较新文件以较旧文件的全部记录开头、且较旧文件此后不再增长，就在发现阶段只保留较新的文件；否则由项目层把第二个来源认领同一键报为归属冲突。子文件的 `sessionId` 实际仍是父 ID：本机 603 条子记录均如此，`agentId` 均与文件名相符。
- 子会话使用 `<父会话ID>/agent-<agentID>` 作稳定键，`ParentID` 为父 ID；不同父会话的同名 agent 不合并，避免不同来源覆盖彼此。主子文件不依赖采集顺序。不读取 `.meta.json` 或 `custom-title.json`。
- `cwd`、`gitBranch`、`version`、`timestamp` 取自记录。每条记录的 `cwd` 是 shell 当时所在的目录，会话中途 `cd` 进子目录后它会变；会话工作目录固定取第一条参与解析的记录（与归属探测 `DescribeProject` 取同一条），之后不再覆盖，否则归属会在采集中途变化，`projects.Manager.Apply` 以冲突拒绝写入。没有 remote URL，仓库地址与规范标识保持未知，不调用 git。

**轮次与条目**
- `user` 记录或合格排队投递中的真实文本、image 或 document 开始轮次；`promptId` 为轮次原生 ID，缺失保持未知。正文只保留用户输入的文字，图片和文档作为附件挂在这条输入上，不在正文里写占位；只有附件、没有文字的输入正文为空串（已知为空，不是未知）。
- 工具结果、`isMeta`、仅供显示的注入记录、纯系统提醒、本地命令输出、任务通知、接续提醒、其他会话消息不作为用户输入。开头完整的 `<system-reminder>` 可剥离，后面真实输入仍保留。正文分类区分空文本、有效文本和明确注入：图片独立输入、提醒后的真实图片可以建轮；明确任务通知或命令输出即使带图片也不建轮。
- 主文件排除 `isSidechain`；独立子文件接受自己的 sidechain 输入。本机子文件有 117 条 sidechain 用户记录，直接全局排除会丢失子 agent 轮次。
- `message.stop_reason == "end_turn"` 表示完成；`[Request interrupted…` 用户控制记录表示明确中断。新输入到来时，上轮仍未结束则为 `unknown`，不猜测为中断。可重试的 `system/api_error` 不直接结束轮次。明确中断事件迟到时，可以将 `open` 或 `unknown` 修正为 `interrupted` 并记录事件时间；不切换当前输入，也不覆盖已确定的 completed/error/interrupted 终态。
- 没有前置输入的残缺文件仍保留助手响应，放入起点未知的轮次，不伪造用户条目。条目归属与输入上下文分别维护：已知 `message.id` 或助手记录 UUID 固定响应的存储轮次；工具结果固定到调用轮次。`parentUuid` 则传递后续新响应的输入上下文。旧响应续块、旧工具结果可能在新输入后到达，它们自身不搬轮次，但后续新响应仍可沿原始父链回到新输入。未知父链回退到当前输入，迟到条目不改变当前输入。
- 助手 API 响应拆成共享 `message.id` 的多条记录；本机所有 24788 条助手记录均只有一个块，并提供 `apiBlockIndex`。块身份为响应 ID + API 块索引 + 记录内位置；老记录退回 UUID + 记录内位置，缺失 UUID 才使用行偏移。同一块重复不新增条目；同文不同块分别保留，同一文本块更新覆盖原条目。
- `text` 为助手正文，`thinking` 为推理，`redacted_thinking` 仅记隐藏数据长度，`tool_use` 为工具调用。文本按[组装规则](#接口语义)保存。签名不保留。
- 附件：用户消息与 `tool_result` 内容里的 `image`、`document` 块，`source.type` 为 `base64` 时解码，为 `text` 时按原文保存；文档名取 `title`。缺少 `source`、其他来源类型（如 `url`）或 base64 无效的块不备份，每块记一条诊断（键含块在内容数组中的位置）；只有这类块的输入仍建立一个正文为空的用户条目。附件只在用户条目首次建立时写入，同一输入的重复记录不重复写。`attachment.type=file`（`@文件`）不备份：本机所见都是压缩后自动重读的文件，不能确定对应哪次用户 `@`，要关联需先在样本中找到稳定的对应字段。
- `tool_use.id` 对应 `tool_result.tool_use_id`；结果可逆序、跨下一轮迟到或缺失。关联回调用轮次，`OK` 为 `!is_error`，缺失结果保持未知。
- `system/compact_boundary` 与 `isCompactSummary` 作为压缩条目，不开新用户轮次。

**用量、标题与忽略项**
- 每次响应仅一条用量，键为 `message.id`；分块反复携带 `message.usage`，最后一条整条覆盖，不能累加。字段为 `input_tokens`、`output_tokens`、`cache_read_input_tokens`、`cache_creation_input_tokens`；缺失/null 保持未知，成本未知。模型取 `message.model`。
- `custom-title.customTitle` 按文件顺序最后一次覆盖，归该会话来源所有。
- 本机共 20 种记录类型。记录目录 `claudecode.Catalog` 处理 `user`、`assistant`、`system`、`custom-title` 及 `attachment/queued_command`；其他 attachment 子类型（`attachment/*`，提示、日期等注入内容）与以下类型忽略：`agent-name`、`api-request`、`api-request-blob`、`api-request-shape`、`atis-latch`、`cost-state`、`file-history-delta`、`file-history-snapshot`、`last-prompt`、`mode`、`pr-link`、`queue-operation`、`relocated`、`tools-used`、`worktree-state`。目录外的新类型每个来源每种记一条 `unknown_record` 诊断，内容仍作为不透明元数据忽略，不因其内部结构不同产生其他诊断。所有记录先解码公共头（type、uuid、parentUuid、isSidechain）：主文件排除 sidechain 后统一保留父链上下文，再按类型解释载荷。被忽略的正文不产生条目，也不更新会话元数据；普通附件、未知类型和控制事件仍可连接后续响应的父链。
- `attachment.type=queued_command` 是内嵌排队投递，正文在 `attachment.prompt`，不是附件文件路径。本机 110 条投递中，30 条 `origin.kind=human`，78 条 `task-notification`，2 条 `peer`；有一条通知重复投递，没有真实排队输入的同文 user 副本。
- 排队输入复用普通 user 的正文分类和轮次建立。嵌套 `isMeta`、peer、任务通知及其他明确非 human 来源不作为输入；老格式缺少 origin 时按正文标记判断，系统提醒后有真实输入则保留，空输入忽略。被忽略的 queued 记录仍保留父链上下文，供后续响应引用其 UUID，但不生成用户条目或新轮次。
- 逻辑输入通过 `source_uuid` 与记录 UUID、`delivery_id` 与 user 的 `deliveryId`、`promptId` 关联；跨载体或重复投递只开一个轮次。无身份字段时使用完整行的字节偏移；不按文本去重，相同文本的不同输入各自保留。重投递旧输入不切换当前输入；身份别名互相矛盾时记录诊断，不合并既有轮次。
- 使用投递记录的 timestamp，缺失或无效时回退到 attachment.timestamp；轮次序号按首次有效输入的文件顺序产生。不能按较早的排队时间回插已写出的轮次，否则批次/重启会改变主键。
- 完整坏行以字节偏移记录诊断；未写完的末行等待追加。历史默认清理周期不能作为本地数据完整性的保证。
- cursor 只保存身份与待关联信息（记录 UUID → 输入上下文、`message.id` 与记录 UUID → 响应归属、输入别名 → 轮次、每块 64 位内容哈希），从不保存消息正文或排队输入的正文；已完成的轮次仍可被迟到的结果和用量找到。64 位哈希只需区分同一块键的不同版本，碰撞无实际影响，且每块条目很小。
- cursor 保留全部身份查找表，不按轮次回收：真实数据中有上千次查找回溯 10–49 轮（重复出现的旧响应及其块、很晚返回的工具结果），安全窗口至少 50 轮，而会话平均约 44 轮，按轮次回收几乎省不下空间，却会让迟到记录重复或丢失关联。实测 cursor 约为文件大小的 3%，最大 3 MiB。若以后成为瓶颈，再考虑按内容压缩，而不是丢弃轮次。

**采集覆盖**
- 格式里没有：`session.repo`（记录不含 remote URL，不调用 git）、`turn.error`（可重试的 `system/api_error` 不结束轮次，没有表示轮次以错误结束的记录）。
- 未采集 `attachment.file`：`@文件` 不备份，原因见“轮次与条目”的附件一条。
- 未采集 `usage.cost`：`cost-state` 记录被忽略；它是会话累计值还是逐响应费用尚未在样本中核实，核实后再决定按哪个键写入用量。
- 未采集 `tool.duration`：工具结果记录的 `toolUseResult` 可能带耗时，尚未在样本中核实字段与单位；核实后从工具结果补写调用耗时。

## Codex

以下来自本机抽样（CLI 0.118 到 0.167 共 35 个压缩会话，外加最近 40 个未压缩会话）。

**文件**
- 正在写的会话：`~/.codex/sessions/YYYY/MM/DD/rollout-<时间>-<id>.jsonl`，只追加（本机 165 个）。
- 已结束的会话被压缩为同名 `.jsonl.zst`（本机 `sessions/` 下 2860 个，`archived_sessions/` 下 149 个，后者全是压缩文件）。压缩文件不再变化；同一会话可能从 `.jsonl` 变成 `.jsonl.zst`，路径随之改变。
- 单行最长约 2.1MB。

**记录**
- 每行都有 `type`、`payload`、`timestamp`、`ordinal`（文件内递增，不重复）。
- `session_meta`（头部）：`id`、`cwd`、`git`、`cli_version`；子 agent 的 `source.subagent.thread_spawn.parent_thread_id` 指向父会话。一个 rollout 文件就是一个会话，键取文件名末尾的线程 ID（`rollout-<时间>-<id>.jsonl[.zst]`），元数据取 `id` 与之相同的头部。本机核实（`make dev-codex-audit`）：分叉的子 agent 文件（632 个）先写自己的头部（含 `forked_from_id`、`parent_thread_id`），再写一份父会话头部的副本；恢复会话的新文件（57 个）只有一个头部，`id` 与 `session_id` 都是原会话 ID，带 `history_base`。按文件取键时没有两个文件共用一个键，工具调用都指向本文件的条目。恢复文件与原会话之间没有关联字段，作为独立会话保存。
- 轮次：`event_msg` 的 `task_started` 开始，`task_complete` 或 `turn_aborted`（中断）结束，都带 `turn_id`。
- 前一轮的 `item_completed` 可能在下一轮 `task_started` 之后才到（本机 16 个文件共 28 条），按 `turn_id` 归回原来那一轮；`turn_id` 与当前轮不同的结束事件不改当前轮；已结束的轮次不再被之后的结束事件改写（第一个结束事件为准）。评审模式的条目带一个没有 `task_started` 的 `turn_id`，单独成一轮，因为没有结束事件，这一轮一直是 `open`。`started_at` / `completed_at` 使用 Unix 秒；条目的 `completed_at_ms` 使用 Unix 毫秒。
- 条目有两套流，**只能取一套**，否则重复：
  - `event_msg` 的 `item_completed`：带 `turn_id`，`item.type` 为 `UserMessage`、`AgentMessage`、`Reasoning`、`CommandExecution`、`McpToolCall`、`FileChange`、`ContextCompaction`、`SubAgentActivity` 等。`UserMessage` 只含真实用户输入（抽样 977 条，无一是注入内容）。
  - `response_item`：模型原始输入输出（`message`、`reasoning`、`function_call` / `function_call_output`、`custom_tool_call` / `custom_tool_call_output`，调用与结果用 `call_id` 对应）。其中 `role=user` 的消息混有注入的上下文（如 AGENTS.md、应用列表），不能当作用户输入。
- 用户图片：`UserMessage` 的 `content` 只有 `local_image` 路径（指向剪贴板临时文件，本机所见均已删除），正文不为它写占位。图片内容在它之前的 `response_item` `role=user` 消息里，是 `input_image` 的 base64 data URL；中间可能隔着 `role=developer` 的消息（本机 236 条带图用户消息中 7 条如此）。解析器暂存这些图片，越过 developer 消息，挂到随后 `UserMessage` 建立的用户条目上；遇到其他记录时丢弃，不记诊断。本机其余 29 条中 27 条在分叉会话复制的父会话历史里，原图已在父会话采集；另 2 条所在的轮没有 `UserMessage`（一条随后是上下文压缩，一条随后直接开始新一轮），这些图没有可挂的用户条目，不备份。暂存的图片随 cursor 保存，若批次边界正好落在两条记录之间，cursor 会暂时含图片的 base64（单张最多 5 MiB），下一批解析后被替换；不改为只存行偏移再回读，是因为 `MaxBytes` 契约要求每批至少一条记录即可停下，回读 `.zst` 文件又需从头解压，为这种少见情况不值得；若 cursor 体积成为问题，可在 `linefile` 增加按偏移读一行的能力后改为回读。`~/.codex/attachments` 下的粘贴文本文件在会话文件与本地状态里都没有引用，无法关联到会话。
- 工具输出图片：`response_item` 的 `function_call_output` / `custom_tool_call_output` 的 `output` 数组里的 `input_image`（base64 data URL），按 `call_id` 挂到同 ID 工具调用的结果条目上。本机核实：`McpToolCall` 的完成事件总在输出前 1–2 行、同一轮，所以 cursor 只保留最近 8 个已完成结果用于匹配；事件结果里偶尔也带同一张图，不重复取。`exec`、`view_image`、`wait` 等工具没有 `item_completed` 事件，asx 不采集这些工具调用，它们输出的图片也就没有可挂的条目，不备份（本机约一半的带图输出属于这类）；要支持需先决定是否从 `response_item` 流补建这些工具条目，并证明不会与事件流重复。本机会话中没有独立的图片生成记录，`image_gen` 只出现在工具清单与正文里。
- 文本按[组装规则](#接口语义)保存；token 字段缺失或为 `null` 时保持未知，与数值 0 区分。
- 模型：`turn_context.model`。
- 用量：较新的版本有 `token_usage_record`（每次响应一条，带 `response_id`）；多数版本只有 `event_msg` 的 `token_count`（`info.last_token_usage`）。**两者不能合并去重**：`token_count` 会漏报部分响应，两边的累计值一旦出现差异就不再一致；本机 172 个带 `token_usage_record` 的会话里，`token_count` 从不早于第一条 `token_usage_record` 出现。规则：会话里出现过 `token_usage_record` 就只用它（`Key` 为 `response_id`）；否则用 `token_count`（`Key` 为 `ordinal`）：累计值与上一条相同是重复通知；累计值增长时按增长量计，因为较早格式也偶尔漏报某次响应自己的事件（本机抽查 3 个会话各有 1–2 处）；第一条或累计值下降（重置）时用 `last_token_usage`。首个轮次之前的累计值只作为起点，不计入。状态随 cursor 保存。
- 累计值不能当作核对基准：分叉或接续的会话开头就带着继承的累计值，累计值也会被重置。
- `Reasoning` 完成条目之后的原始推理记录用于补充同一条目的加密长度，不新增第二条条目；缺少对应完成条目的原始推理不单独生成条目。
- 推理块的 `encrypted_content` 约占文件体积 20%，只记长度；`compacted` 记录含加密压缩块。
- 标题不在会话文件里，而在 `~/.codex/session_index.jsonl`：每行 `id`、`thread_name`、`updated_at`，同一会话以最后一行为准（本机 641 行，只有部分会话有标题）。它是独立的来源（种类 `session_index`），有自己的状态机与只含续读位置的 cursor，只产生标题记录。
- 项目识别（`DescribeProject`）与解析取同一份头部：先出现的头部给出会话元数据，键仍取文件名末尾的 ID；之后出现的、`id` 与文件名相同的自有头部覆盖它。分叉文件先写自有头部，所以不会把父会话的项目授予子会话。新版本的恢复文件命名为 `rollout-<时间>-<原会话ID>_<新会话ID>.jsonl[.zst]`，只带原会话的头部，项目与工作目录都取这个头部。自有头部落在 `linefile.Probe` 的读取范围之外时，项目识别只能用较早的头部，可能与完整解析不同；本机分叉文件都先写自有头部，未见这种情况。
- 仓库：`session_meta.git.repository_url` 原样保存；规范化标识 `RepoID` 由 capture 写入前用 `internal/repoid` 推导，provider 不填。
- 其余类型（`world_state`、`inter_agent_communication_metadata`、`thread_settings_applied` 等）忽略。

**记录目录**
- `codex.Catalog` 按“顶层类型 / `payload.type` / `item.type`”登记 rollout 记录：已处理的逐个列出，每个都有样例；目录外的类型每个来源每种记一条 `unknown_record` 诊断，记录本身照常交给解析器（多数会被忽略）。通配符只覆盖直接下一级，所以 `event_msg/*` 不覆盖 `item_completed` 的条目类型。
- 忽略：`event_msg/*`（其余事件是流式过程或与 `item_completed` 重复的副本）；`response_item/*`（其余原始输入输出，正文与工具取自事件流，见上方工具输出图片一条）；`event_msg/item_completed/SubAgentActivity`（内容结构未在样本中核实，子 agent 的会话在它自己的 rollout 文件里采集；核实后再决定是否作为工具条目）；`compacted`（加密压缩块，压缩条目取自 `ContextCompaction`）；`world_state`、`inter_agent_communication_metadata`、`thread_settings_applied`（不含会话正文或元数据）。
- 已知 `item_completed` 还有其他条目类型（文档里的“等”），它们在真实数据上会以 `unknown_record` 出现；按诊断逐个核实后登记为处理或忽略。

**采集覆盖**
- 格式里没有：`usage.cost`（用量记录只有 token 数）、`attachment.document`（本机样本中没有文档输入）。
- 未采集 `attachment.file`：用户消息的 `local_image` 只是剪贴板临时文件路径，本机所见均已删除；`~/.codex/attachments` 的粘贴文件没有被会话引用。原因见上方“用户图片”一条。

## OpenCode

以下事实来自 `make dev-opencode-audit` 对本机库副本的结构统计（9 个会话、28 条消息、7 个 part），样本小，格式仍在迁移中（库内 65 条迁移记录）。

- `~/.local/share/opencode/opencode.db`（SQLite，WAL 模式），本机库约 28 MB、WAL 约 0.7 MB。时间列均为毫秒整数。
- `session_v2`：每行一个会话，含 `project_id`、`directory`（非空，即工作目录）、`parent_id`、`title`、`version`（agent 版本）、`model`（JSON：`id`、`providerID`）、会话级 token 汇总列与 `time_created`/`time_updated`；每行都被原地更新过。
- `session_message`：`(session_id, seq)` 唯一，`seq` 给出会话内顺序；`type` 列有 3 种取值；`data` 为 JSON：用户输入在 `content[]`（`type`、`text`），助手正文在 `text`，另有 `model`、`finish`（`stop`、`tool-calls`、`error`）、`error`、`tokens`（`input`、`output`、`reasoning`、`cache.read`、`cache.write`）、`time`（`created`、`completed` 等）。一半的行在创建后被原地更新。
- `session_part`：`(message_id, ordinal)` 唯一，`type` 为 `text`、`reasoning`、`tool`，工具 part 带 `call_id` 与 `data.state`（`status`、`input`、`content`）；推理 part 只有加密内容。所有行都被原地更新过。
- `blob`/`blob_ref` 存附件，本机为空。没有删除标记列，删除只能通过行消失发现。
- 轮次如何由消息类型划分：待核实（审计脚本已加按 `type` 分组的键路径与每个会话的类型顺序）。
- 同库有 `credential`、`account` 等表，**不读**。
- 采集覆盖：尚未实现，所有字段声明为未采集；实现时按样例逐项改为已采集或格式里没有。
**只读读取方式（OpenCode 实现前确定）**

OpenCode 的数据是 SQLite 库。即使以只读模式打开，WAL 模式下读者也会写 `-shm` 中的读标记，这违反“agent 数据只读”；且 `archtest` 禁止 provider 导入 `database/sql`。计划：

- 快照与查询放在 `opencode` 包内，它是唯一允许导入 `database/sql` 与 SQLite 驱动的 provider 包，在 `archtest` 中作为显式登记的例外；其他 provider 包仍禁止。目前只有一个数据库型 agent，抽出公共包没有第二个使用者来校验接口；出现第二个时，把快照与水位续读抽成公共包，例外随之移过去。
- 先用 `os.Open` 把库文件及 `-wal` 复制为本项目数据目录下的快照，再打开快照读取；agent 文件只被读取，`providertest` 的只读冻结检查照常适用。两个文件不是原子复制，agent 可能在中途检查点：复制前后比较两者的大小与修改时间，不一致则重试，快照打不开按暂时不可读处理。
- cursor 记录行级水位（如 `time_updated`、行版本），不用字节偏移；契约另写 `providertest.RunDB`，覆盖原地更新、删除、快照落后于 WAL。
