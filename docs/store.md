# 存储接口语义

签名以 `internal/store/store.go` 为准，行为由 `storetest.Run` 约束；`memstore` 是参考实现，`store/sqlite` 是生产实现。本文写签名之外、调用方和实现都必须遵守的语义。建模规则（主键、未知、覆盖写）见 [data-model.md](data-model.md)。

## 错误

- 读取不存在的记录返回包装了 `store.ErrNotFound` 的错误。
- 游标格式错误或不是本次查询发出的，返回包装了 `store.ErrInvalidCursor` 的错误。

## 写入

- `store.Writer` 只由采集引擎使用。实现不保留、也不返回调用方数据的引用；context 已结束时什么都不写。
- `Apply` 在一个事务里写入批次与来源状态，并清除该来源的错误。每条记录整条替换同主键的旧记录，包括所属来源；同一批次里重复的主键按顺序写入，最后一份为准（诊断先到者胜），所以 provider 不必去重。
- `Replace` 在一个事务里做 `ResetSource` 加 `Apply`。
- `ResetSource` 删除该来源产生的全部数据及其状态。
- `MarkSourceError` 记录错误，保留 cursor 与指纹。
- 来源以 `SourceRef` 全部字段识别；指纹原样存取。

## 读取有界

会随采集内容增长的读取（会话列表、条目、搜索命中）都分页，单次调用不会无界。

- `Limit <= 0` 取 `DefaultPageSize`，超过 `MaxPageSize` 截到上限（`PageSize` 实现这条规则）。
- 条目页还在正文即将超过 `MaxItemPageBytes` 前停止；一页至少一条，所以单条超大条目仍能前进。SQLite 逐行读取，页满即停，最多多出那一条表明页已满的条目。
- `Cursor` 首页为空，之后传上一页的 `Next`，最后一页 `Next` 为空。游标记录排序中的位置而不是偏移：翻页期间写入、排在游标之前的记录不会返回，也不会重复返回。游标只对发出它的查询有效（`Limit` 可以变），其他情况是 `ErrInvalidCursor`。各实现共用 `EncodeCursor`/`DecodeCursor` 的格式，校验行为一致。
- `GetSession` 返回的 `SessionDetail` 不含条目正文（一个会话可达几十 MB），大小只随轮次和用量行数增长；轮次按 `Seq`，用量按轮次再按 Key 排序。正文用 `ListItems` 读。
- `ItemQuery` 读一个会话的条目，按轮次、条目序号排序，从 `FromTurn` 的第一条开始。`Kinds` 在分页前过滤，空表示全部；此时 `ToolCalls` 只含以返回条目为键的调用元数据。
- `ItemPage` 覆盖一段 (轮次, 条目序号) 位置：从游标（或 `FromTurn`）之后到本页最后一条，最后一页到结尾。`ToolCalls` 是以该段内条目为键的调用，所以翻完整个会话时每条条目和每个调用恰好出现一次。
- `ItemPage.Attachments` 只是本页返回条目上的附件引用（类型、名称、媒体类型、原始字节数、是否存了内容），按条目再按 `Index` 排序，不含内容；内容用 `GetAttachment` 逐个读，单个最多 `model.MaxAttachmentBytes`。不存在的键返回 `ErrNotFound`。

不分页的读取：

- `ListSources` 返回完整来源状态（含 cursor），只给采集用。状态展示用 `Counts` 与 `SourceErrors`，它们不读 cursor，库再大状态查询也很小。
- `SourceErrors` 按路径、单元、agent 排序，`limit <= 0` 返回全部；`SourceError` 不含 cursor 与指纹。
- `Diagnostics` 按最新优先，再按来源路径与 Key 排序，`limit <= 0` 返回全部。它随 agent 文件中不同问题的数量增长，而不是随内容增长，所以不分页。同一诊断以 (来源, Key) 识别，首次出现时间为准。

## 会话筛选与排序

- `SessionQuery` 按 `LastActiveAt` 降序，未知排最后，再按 agent 与原生 ID 升序。
- `SessionFilter` 按 `LastActiveAt` 匹配：`Since` 含、`Until` 不含；`LastActiveAt` 未知的会话不匹配任何时间条件。空字段匹配全部。`Models` 在会话任一轮次用过其中一个模型时匹配。`Subagent`：nil 全部，false 只主会话，true 只子 agent。
- `CwdUnder` 匹配一个清理过的绝对路径及其子孙，区分大小写；未知 cwd 不匹配，`/` 匹配所有已知 cwd。SQLite 的 `LIKE` 默认只对 ASCII 不区分大小写，因此另做精确前缀比较，与 memstore 的字节语义一致。
- `Owners`、`Teams`、`Scope` 由服务端根据认证身份和分享记录求值，本地存储忽略。

## 搜索

- `SearchQuery` 用 `textindex` 的语义匹配 `Text`（共用分词，各组 AND）；没有词元的文本没有命中。字段为空时搜 `DefaultSearchFields`。`FieldOf` 把条目类型映射到搜索字段（空串表示不可搜），`KindsOf` 是它的反向映射。
- 工具结果只匹配开头 `ToolResultIndexBytes`：工具输出占文本的大部分，却很少是要找的内容；读取仍返回全文。
- `SearchHit` 是一个命中的标题或条目；标题命中的 `TurnSeq`、`ItemSeq` 为 nil。`Snippet` 取自原文，宽 `SnippetRunes`。
- `SortTime`（默认）先按会话排序（同 `SessionQuery`），会话内标题命中在前，再按轮次与条目。`SortRelevance` 返回同样的命中，顺序由实现定义；相关度会随库变化，所以跨页不重复的保证只在已见命中的排名不变时成立。memstore 的相关度就是时间顺序。
- SQLite 搜索全部在 SQL 中完成（FTS 匹配 textindex 词元、类型与会话筛选、排序、键集分页）：每组渲染为一个带引号的短语，前缀组加星号，各组 AND；多取一行判断是否有下一页；只在相关度排序时计算 FTS 排名。只为本页命中读取正文生成摘要，每读一行就丢弃全文，一页不会同时持有全部原文。

## 统计

- `StatsQuery` 汇总匹配 `Filter` 的会话的轮次；`Location` 是按日分组的时区，nil 为 UTC。SQL 按轮次汇总，分组在 Go 中完成，使调用方时区精确作用于按日分组。
- `StatsRow` 每组一行，按 Key 排序；Key 为空表示分组值未知。`Sessions` 是该组轮次涉及的不同会话数；token 与费用是这些轮次用量行的和。
- 每个 `Unknown*` 按字段统计没有用量行带该值的轮次数：有输出但没有输入 token 的轮次只算输入未知。未知值从不计入和，所以只有对应未知数为 0 时这个和才完整；没有任何轮次带该值时，小计是未知而不是 0。

## SQLite 实现

- 一个写连接加一组只读连接（WAL）：界面查询不等采集提交，慢查询也不拖住写入；写事务内每种语句只预编译一次。
- 每类记录一张带真实列的表，行上记录产生它的来源的整数 ID（重置来源时按它删除）；过滤、排序、分页、统计汇总都在 SQL 里完成。
- 搜索用不存副本的 FTS5 表（条目、标题各一张），索引只存 textindex 词元，原文只在记录表里存一份。摘要在行扫描时立即生成；单条正文仍需整条读入内存，这不是单条文本的内存硬上限。
- 写连接开启 `SQLITE_FCNTL_PERSIST_WAL`：最后一个写入者关闭后 `-wal`、`-shm` 仍保留，只读连接不需要数据目录的写权限也能打开（如 Codex 沙箱中运行的 `asx`）。不保留时，只读打开要先创建 `-shm`，在不可写的目录里会失败。
- WAL 加 `synchronous=NORMAL` 能抵御应用崩溃；断电可能丢失最后几次提交，由采集从 agent 文件重做。
- UPSERT 保留行 ID，它同时是 FTS 的 rowid；不存副本的 FTS 表替换词元时必须显式删除旧词元。重置来源时先删索引词元，再删它们引用的行。
- 会话排序写成全部升序的键（未知活动时间排最后、最新在前、再按 agent 与原生 ID），游标位置可以作为一个行值比较；未知时间共用 0，只按键排序。
- 表结构版本变化时删库重建（虚表先删，连带其影子表），不做原地迁移：每一行都由 agent 文件派生。

## 规模参考

本机只读实测（开发库，见 [dev.md](dev.md)）：全部 Codex 数据建库 1.5GB，其中条目原文 1.2GB，常用词搜索 60–250ms（不含进程启动）。Codex 与 Claude Code 全量冷启动 3 分 23 秒，库 1.7GB，平均约 1.5 核，内存峰值 82 MiB。数字随数据量变化，用于判断量级，不是性能保证。
