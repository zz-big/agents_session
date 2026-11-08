# F 实现与验收报告

已实现 Claude Code 主会话、子 agent 及内嵌 `queued_command` 采集，接入现有调度、SQLite、搜索和重启链路。此前“忽略所有 attachment”的规则已修正：真实排队输入进入轮次，任务通知和 peer 消息不成为用户输入。

## 实现与职责

- `claudecode.go`：只读发现、版本探测、统一来源路径解释。
- `parse.go`：把完整行交给状态机，批次内每个会话、轮次只带最终状态；续读、前缀校验和批次边界由共用的 `internal/provider/linefile` 负责（Codex 同样使用）。`cursor.go`：cursor 内容和索引校验，外壳校验和由 `linefile` 负责。
- `record.go`：原始格式和正文分类；未知 attachment 保持不透明，只有 queued_command 解码其内嵌字段。
- `input.go`：普通/排队输入归一化、来源过滤、逻辑输入身份和建轮次。原生身份别名共同识别一次输入；不使用文本哈希作为生产去重依据，不用排队时间回插已产生的轮次。重投递不改变当前输入；矛盾身份产生诊断，不合并既有轮次。
- `state.go`：响应/助手记录的存储归属、父链输入上下文和用量。两种归属刻意分开：旧响应续块本身仍属于旧轮次，但它位于新输入后的父链上时，后续新响应可以归新输入。
- `blocks.go`：块去重和工具关联。结果条目回到调用轮次，结果记录在原始父链中的输入上下文独立保留，重复结果也不覆盖该上下文。
- Cursor 保存身份和 pending 调用，不保存完整消息正文。工具参数摘要最多 512 字节，工具文本最多 64 KiB；身份表随历史增长，没有固定上限；块内容哈希存 64 位以缩小每块条目。`asx-dev status` 显示 `cursor_bytes` / `cursor_max`，使每次追加的续读成本可见。
- 改编的 agentsview 路径、固定 commit、MIT 声明见 `THIRD_PARTY_NOTICES.md`。增量状态与逻辑身份衔接由本项目实现；没有引入依赖或抽取跨 agent 的公共状态机。

格式事实与具体身份/轮次规则以 `docs/provider.md` 为准。存储接口、统一模型和公共测试契约未改变。

## 自动验收

| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| 文件发现、任意批次一致、追加、前缀重写、尾部、确定性、损坏 cursor | `TestFileContract`、`TestLegacyBlocksAndLateEvents`、`TestQueuedInputsAndOwnership` 内的 `providertest.RunFile` | pass |
| 不改 agent 数据，不执行程序或访问网络 | `TestAgentDataIsReadOnly`；RunFile 的 `agent files are only read` | pass |
| 版本取自文件；路径边界；取消 | `TestDetectionAndSourceBoundaries` | pass |
| 普通轮次状态、真实输入、提醒过滤、分块去重、同文不同块、最后用量覆盖、nil/0、工具关联、推理、标题、压缩 | `TestSessionSemantics`，输出总量独立断言为 24 | pass |
| 子 agent 父关联、同名 agent 隔离、主文件 sidechain 与路径身份 | `TestSubagentIdentity`、`TestSubagentKeysAreScopedToParent`、`TestMainSidechainDoesNotChangeSession`、`TestProjectNamedSubagentsIsStillMain` | pass |
| 老格式多块、重复 UUID、跨轮迟到结果/响应/用量、隐藏推理长度 | `TestLegacyBlocksAndLateEvents` | pass |
| 同块更新保留身份，原文空白不丢失；未知起点不伪造用户输入 | `TestBlockUpdatesAndPromptWhitespace`、`TestOrphanResponseHasUnknownStart` | pass |
| 坏行偏移、尾部半行、超过 1 MiB 的行 | `TestMalformedAndPartialRecords`、`TestLongLine` | pass |
| 工具原长度、截断、pending 恢复；cursor 不保存完整工具正文 | `TestToolTextAndCursorAreBounded` | pass |
| 排队输入插在响应分块之间；旧响应续块及旧工具结果的后继新响应沿正确输入上下文路由 | `TestQueuedInputsAndOwnership`：7 轮、16 条目、7 响应，输出总量 40；逐条核对 usage.TurnSeq 和旧调用的 ResultItemSeq | pass |
| queued/user 镜像双向去重；source/delivery/UUID 重投递；相同文本不同身份分别保留；无身份旧格式；嵌套 meta/peer/通知/未知来源/空输入过滤；时间回退 | `TestQueuedInputsAndOwnership` | pass |
| 晚到镜像不切回旧轮；重复旧工具结果不新增条目，也不把后续新响应拉回旧轮 | `TestQueuedMirrorsKeepLatestInput`、`TestQueuedDuplicateResultKeepsContext` | pass |
| 冲突输入身份不合并轮次，诊断具有来源和偏移 | `TestConflictingInputIdentitiesAreDiagnosed`，并通过 RunFile | pass |
| 主/子文件的 queued sidechain 规则 | `TestQueuedSidechainPolicy`，并通过 RunFile | pass |
| SQLite 两家 agent 共存，pending 中重启 | `TestClaudeCaptureAcrossRestart` | pass |
| 实际 watcher 收到半条 queued 行不建轮，补全后采集；投递后、镜像/续块/结果前重启，再无变化重启 | `TestQueuedInputAppendAndRestart` | pass |
| 普通与排队状态的 cursor fuzz | `FuzzCursor`、`FuzzQueuedCursor` | pass |
| vet、全库 race tests、构建 | `make all` | pass |
| 双 agent 假主目录、排队正文/标题/子会话搜索、第二写入者拒绝 | 当前源码隔离快照内的 `make stack-test`：9 来源、8 会话、来源错误 0；3 条已知 Codex fixture 诊断 | pass |

隔离栈还运行了同一独立 Python 审计器：12 条真实输入、12 条用量、输出 token 68 均与假数据数据库一致；10 条可解析父链归属一致，2 条样例父链未解析并单列。

新增 `queued.jsonl` 与对应 golden，固定新行为：逻辑输入去重、上下文与存储归属分离、通知过滤。既有四组 main/child/legacy/malformed 快照语义保持不变；没有修改 Codex golden。生成的边界变体用直接断言，不复制大份 golden。

## 本轮真实数据验收

通过项目内 `.local/dev/claude-real-home/.claude` 访问别名只读访问现有 Claude 目录；别名主目录不含 Codex。这次使用独立的新数据库 `.local/dev/data-real/queued-acceptance/asx.db` 做冷启动，保留已有混合数据库，没有通过修改其内部表来触发重采集。

所有真实采集与审计都通过 `dev-real-*` 目标，传入同一 `REAL_ENV`：

```text
ASX_AGENT_HOME=$(CURDIR)/.local/dev/claude-real-home ASX_DATA_DIR=$(CURDIR)/.local/dev/data-real/queued-acceptance
```

| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| 采集前清单 | `make dev-real-claude-audit MODE=before`，带上述 REAL_ENV | 只存哈希化路径、权限/大小/mtime、会话 SHA256；不读设置或外部附件正文 |
| 冷启动采集与库状态 | `make dev-real-capture` → `make dev-real-status`，带上述 REAL_ENV | 18 来源、18 会话、错误 0、诊断 0；采集 4.891s；主库 73,170,944 字节 |
| 排队来源区分 | 审计直接统计原始记录的 attachment.origin.kind | 30 human、78 task-notification、2 peer；通知/peer 不作为真实输入 |
| 全部有序用户输入 | `make dev-real-claude-audit MODE=verify`；Python 独立按原生身份建输入清单，用摘要与 SQLite 用户条目顺序比较 | 775 条输入，其中 30 条有排队投递；不一致会话 0 |
| 每响应四类 token | 同上；独立按 message.id 取最后值逐条比较 | 18 会话、12,234 响应；输出合计 7,811,675；不一致会话 0 |
| 响应归属 | 同上；从每个响应的首条记录沿原始 parentUuid 全文件回溯到真实输入，不调用 Go parser 的路由逻辑 | 12,098 条可解析归属全部一致；136 条原始父链不可解析，单独报告，未视为已验证 |
| agent 数据不变 | 同上；前后递归元数据及会话内容哈希比较 | `agent_metadata_and_transcripts_unchanged=true` |

脚本不打印真实提示、路径、原生 ID 或摘要；摘要仅在本机内存中用于比较。无变化再采集的最终数据由 app 集成测试覆盖；真实数据未做长期监听和 GUI 操作。

## 命令与契约

Commands run:

```bash
go test ./internal/provider/claudecode -update
go test -race ./internal/provider/claudecode ./internal/app ./internal/archtest
go test ./internal/provider/claudecode -run '^$' -fuzz '^FuzzQueuedCursor$' -fuzztime 5s -parallel 2
make all
make stack-test  # current-source isolated snapshot
make dev-real-claude-audit MODE=before  # with REAL_ENV above
make dev-real-capture                  # with REAL_ENV above
make dev-real-status                   # with REAL_ENV above
make dev-real-claude-audit MODE=verify  # with REAL_ENV above
git diff --check
```

Interface changes: none。provider/model/store 和共享契约套件没有改变，没有新增依赖，也没有提升已有解析器或表结构版本。新增的内部 cursor 状态随新库创建；缺少必要状态的 cursor 返回 Reset，不实现旧开发状态兼容。既有未变来源不会仅因本轮代码修改自动重采集，已有开发库需要另行重建才能得到新语义；本轮没有删除原混合库。

任务、原始格式、数据模型和架构文档已同步替换“全部忽略 attachment”的旧结论，开发文档增加有序输入与独立归属核对的边界。

Open issues / verification limits:

- 136 条响应缺少可回溯的完整原始父链，不能独立证明其轮次归属；解析器按已记录的身份/当前输入回退规则处理，合成样例覆盖这些机制。
- 未验证 GUI、长时间真实文件监听、峰值内存；其他附件子类型、外部工具结果文件、图片正文仍不采集。成本、恢复 agent 会话、OpenCode 和桌面/网页对话不在范围内。

## 审核后修改

- 抽出 `internal/provider/linefile`：Codex 与 Claude Code 原各有一份续读循环（前缀哈希、seek、完整行、`MaxBytes`、`More` 探测）和 cursor 校验外壳，且已出现分歧（截断检查、诊断来源填写时机）。现由一处负责，zstd 作为解码器传入。cursor 外壳格式不变，Codex 已有 cursor 继续有效。
- Claude Code 批次去重：会话每批一行（此前每条记录一行），轮次每批只留最终状态（此前每条 assistant 记录一份）。Batch 本就按键替换，结果不变，只减少写入；golden 未变。
- `Detect` 每个文件只读前 64 行。
- 块哈希截为 64 位，cursor 版本升为 2：旧 cursor 返回 Reset 并重新解析，不做兼容。
- 不回收已结束轮次的锚点和块身份：真实数据中身份查找会回溯 10–49 轮，按轮次回收几乎省不下空间，统计见 [G-backfill-report.md](G-backfill-report.md)。

| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| 续读契约：半行等待、无进展返回原位置、批次至少一行、前缀重写与超过前缀的截断触发 Reset、超长行、解码流偏移、cursor 外壳拒绝篡改 | `internal/provider/linefile` 的 `TestPartialLineWaitsForAppend`、`TestBatchLimitKeepsAtLeastOneLine`、`TestRewriteAndTruncationReset`、`TestLongLine`、`TestDecodedOffsets`、`TestCursorEnvelope` | pass |
| 每批会话、轮次各一份最终状态 | `TestBatchCarriesFinalStateOnce`（恢复旧写法即失败） | pass |
| 版本探测只读前 64 行 | `TestDetectReadsOnlyLeadingLines`（去掉上限即失败） | pass |
| 全量与端到端 | `make all`；`make stack-test`：9 来源、8 会话、错误 0 | pass |
| 真实数据回归（新库 `.local/dev/data-real/linefile-check/`，REAL_ENV 同上） | `dev-real-claude-audit MODE=before` → `dev-real-capture` → `dev-real-status` → `MODE=verify` | 18 来源、错误 0、诊断 0；采集 4.635s；库 72,785,920 字节；777 条输入、12,268 条用量、12,118 条归属均一致，150 条父链不可解析；agent 数据不变 |
| cursor 大小 | 同一真实数据，对比上一轮库 | 合计 7,712,235 → 6,559,005 字节，最大 3,382,551 → 2,868,183 字节（真实数据在两次之间略有增长） |

## 三项回归修复（本轮）

修复审核复现的三个问题，未改变公共接口、依赖或 cursor/schema 版本，也未改动共用续读模块及其契约。

- 公共头与载荷解码分开：`recordHeader` 只保留 type/UUID/parentUuid/sidechain。`consume` 在主文件 sidechain 过滤后统一继承父链，再分派载荷；删除各输入分支中重复的 `anchorIgnored` 补偿逻辑。普通附件、未知类型、system 和控制记录都可连接父链，但忽略的载荷不产生模型记录或更新会话元数据。
- 显式中断的状态转换由 `state.go` 的 `interruptTurn` 拥有：只将 open/unknown 修正为 interrupted，不切换当前输入；已完成或已确定的终态保持原结束状态和时间。控制记录的上下文通过同一公共入口保留。
- `classifyPromptText` 显式区分空文本、有效文本、注入内容；`input.go` 仅对未被明确阻止的内容组合图片。图片独立输入、提醒后的图片继续有效；任务通知、命令输出等不能借图片重置输入资格。

| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| 普通附件、未知类型、system 的父链不丢失，主文件 sidechain 元数据不进入父链，忽略正文不更新会话数据 | `TestOpaqueMetadataPreservesAncestry` + `providertest.RunFile` | pass |
| 新输入之后迟到的明确中断修正旧 unknown；重复中断不改写结束时间；后续响应和当前输入保持归属 | `TestLateInterruptionResolvesUnknown` + `providertest.RunFile` | pass |
| 已完成轮次不被迟到中断降级，控制记录仍传递正确父链 | `TestLateInterruptionPreservesCompletedTurn` + `providertest.RunFile` | pass |
| 通知/命令/peer/接续文本带图片仍不建轮；真实图片独立输入、提醒+图片、正文+图片及 queued 图片均保留 | `TestInjectedImagesCannotOpenTurns` + `providertest.RunFile` | pass |
| 上述三种状态经每行提交、SQLite 停止/重启后恢复，再次无变更重启无重复 | `TestClaudeReviewRegressionsAcrossRestart` 的 ancestry / late-interruption / input-images 子测试 | pass |
| 原审核三个复现样例保持原样重新验证 | `.local/review-probes/queued-review-overlay.json` 中的 `TestReview*` | pass |
| 全量检查 | `make all`：vet、race tests、构建 | pass |
| 假主目录全链路 | 当前源码隔离快照内运行 `make stack-test`；保留项目已有开发数据，结束删除快照 | pass：9 来源、8 会话、来源错误 0，3 条已知 Codex fixture 诊断；搜索与写锁检查通过 |

新增三组脱敏 fixture 与 golden：`ancestry` 固定旧父链响应的轮次；`late-interruption` 固定 unknown 到 interrupted 的状态修正及事件时间；`input-images` 固定注入图片过滤与真实图片保留。没有重写既有 golden；三个核心回归在修复前失败，修复后通过。

Commands run:

```bash
go test ./internal/provider/claudecode -run 'TestOpaqueMetadataPreservesAncestry|TestLateInterruptionResolvesUnknown|TestInjectedImagesCannotOpenTurns|TestLateInterruptionPreservesCompletedTurn' -update
go test -race ./internal/provider/claudecode ./internal/app ./internal/archtest
go test -overlay .local/review-probes/queued-review-overlay.json ./internal/provider/claudecode -run '^TestReview' -count=1
make all
make stack-test  # current-source isolated snapshot
git diff --check
```

本轮尚未重新采集真实 agent 数据；前面真实数据统计属于各自对应的既往验收。此次修复以新建假主目录和临时 SQLite 验证，不对旧开发库作兼容迁移或历史回补。
