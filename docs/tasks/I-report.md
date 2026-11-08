# I：历史读取实现与验收

2026-11-08。已实现 `asx read`，包含跨 agent 引用、默认精简、整轮预算窗口、脱敏、工具摘要、完整轮次和 `latest/--here`。按用户要求，恢复命令从 I 移出；新增的 `Resumer`、`app.ResumeCommand`、provider 恢复实现、读取视图回调和输出字段均已删除，provider 最终没有改动。后续恢复任务见 [client.md](../client.md)。未执行 commit/push。

## 职责与契约

| 路径 | 责任 |
|---|---|
| `cmd/asx/read.go`、`options.go` | 引用/参数校验、latest 解析；调用 service 与 readview |
| `cmd/asx/main.go`、`run.go` | 工作目录获取一次、依赖注入、连接生命周期及退出码；read 错误默认也脱敏 |
| `internal/readview/select.go` | 按元数据建轮、最终回复选择、变化检查 |
| `internal/readview/window.go` | 整轮预算、最新后缀、已省略范围 |
| `internal/readview/read.go` | 窗口模式输出前重试一次；完整轮次流式输出不重试；每个会话刷新后才继续 |
| `internal/readview/text.go`、`render.go` | 脱敏后截断、安全展开命令、文本/JSON 展示 |
| `internal/redact` | 纯文本匹配、原始字节位置、重叠消解；不接触文件和网络 |
| `internal/store/sqlite`、`memstore` | 类型过滤在分页前执行、工作目录边界匹配 |

接口变更仅三项，均已在 [I-read.md](I-read.md) 明确：

1. `store.ItemQuery.Kinds`：空或 nil 保留原有全部读取；有过滤时条数/字节分页只计匹配项，工具元数据限定在返回条目中。查询 cursor 绑定类型过滤。
2. `store.SessionFilter.CwdUnder`：清理尾斜线，路径边界与大小写敏感；SQLite 转义 LIKE 通配符，并用精确前缀比较保证大小写与 memstore 一致。
3. `archtest` 仅在 `cmd/asx/main.go` 允许 `Getwd`；读取视图和脱敏新包注册分层/只读检查，保留所有写文件、进程和网络禁令。

`service` 接口、model、表结构、采集解析器与 provider golden 均未改动；没有依赖或契约版本升级。`readview.Reader` 是 Get/Items 两方法的窄接口，由现有 `service.Sessions` 满足。分页统一复用 `export.Walk`。

## 行为边界

- 默认每轮保留用户输入和最后助手回复；空轮次、只有工具的轮次仍展示，未完成和无回复明确标记。`--replies all` 保留中间回复；`--tools` 只读调用摘要，不读结果正文。
- 先完整字段脱敏，再按 UTF-8 字节截断。截断不拆替换标记，只有最终输出中的匹配计入 redactions；丢弃轮次、中间回复和重试不重复计数。被截断的字符串复制后保留，避免短切片继续持有整段大正文。
- 每会话默认计费成本为截断后正文字节加每轮 64；默认预算 32768。保留最新完整轮次，输出正序，单轮超限例外。实际输出含格式开销，可以超过预算；这不是输出文件大小硬上限。省略提示提供提高预算的命令，敏感 ID 的展开命令隐藏。
- `--turn N --full` 仍默认脱敏，但绕过两种字节限制并流式输出；`--raw` 才关闭脱敏。
- read 过滤参数只影响 latest 解析，显式 agent/ID 直接读取；相同身份去重并保持输入顺序。Getwd 失败只影响 `--here`，帮助和其他查询仍可运行。

## 自动验收

| 验收项 | 存在并运行的测试 | 结果 |
|---|---|---|
| 类型过滤后分页、排除工具结果、仅返回对应调用元数据、cursor 绑定 | storetest `read: kinds filter before paging and byte cap`，两种 store 的 `TestContract` | 通过 |
| 匹配正文触发字节上限，超大单条仍前进 | storetest `read: matching item bytes bound each filtered page` 及上项 | 通过 |
| cwd 边界、根、尾斜线、大小写、未知值及 `%`/`_`/反斜线 | storetest `read: cwd boundaries wildcards and case`，两种 store | 通过 |
| 默认精简、最终回复跨页、全部回复/工具摘要、工具独占和空轮次、完整读取绕过预算 | `TestSelectionFinalReplyAndExpansions` | 通过 |
| 默认读请求只含 user/assistant，不请求结果正文 | 同上，Reader wrapper 独立检查 Kinds | 通过 |
| 最新后缀、顺序、计费、超限单轮、2000 个零正文轮次淘汰 | `TestWindowBudgetEmptyAndOversizedTurns` | 通过 |
| 全部脱敏规则的伪造正例、普通代码/路径/hash 反例，重叠匹配 | `TestRulesAndNegatives`、`TestOverlapUsesOriginalText` | 通过 |
| 常见凭据写法：字母数字令牌、env 复合键（`*_TOKEN`、`*_PASSWORD`、`*_SECRET_*`）、JSON/YAML 冒号、`--token=`、Bearer、Google/Stripe 密钥 | `TestCommonCredentialFormsAreRedacted` | 通过 |
| 计数、类型、占位符、代码引用、元数据键（`*_FILE`、`*Source`）与路径值不误伤 | `TestCredentialKeysWithOrdinaryValues` | 通过 |
| 私钥跨截断位置、UTF-8、可见替换计数、raw、头部脱敏、隐藏敏感展开命令 | `TestRedactionBeforeCutAndHeaderCoverage` | 通过 |
| 元数据变化只重试一次，完整模式不重试，JSON 合法且 changed 标记 | `TestVisibleChangeRetriesAndFullDoesNot` | 通过 |
| 新旧轮追加、来源重置且 Seq 复用，预算内保持整轮和时间正序 | `TestWindowAndFullMutationBoundaries` | 通过 |
| 同元数据、同长度替换可以未被探测的明确边界 | `TestSameMetadataReplacementIsDocumentedLimit` | 通过 |
| 读错误、取消、默认模式写失败后不读下一会话、完整模式翻页前刷新且失败停止 | `TestFailuresCancellationAndNoNextSessionRead` | 通过 |
| Codex/Claude 真实采集 fixture 集成，文本/JSON 稳定输出，多引用去重，不含 resume | `TestReadFixtureContracts` | 通过 |
| latest、here 使用注入目录、help、错误用法先于配置访问 | `TestReadLatestHereAndUsage` | 通过 |
| `latest~N` 按列表顺序回溯、与 latest 去重、超出范围退出 1、格式错误退出 2 | `TestReadLatestOffsets` | 通过 |
| 未知会话/轮次、只读文件核对、取消 | `TestReadUnknownAndReadOnly` | 通过 |
| 子会话 ID 包含斜线、错误中的 ID 默认脱敏及 raw | `TestReadSubagentAndErrorRedaction` | 通过 |
| 新包分层、只读及 Getwd 权限仅入口可用 | archtest `TestLayering`、`TestAgentDataIsReadOnly`、`TestCLIEntryPermissionsStayScoped` | 通过 |
| 全仓 vet、race、构建 | `make all` | 通过 |
| 假主目录全链路、第二写入进程拒绝 | 隔离工作副本 `make stack-test` | 通过：9 来源、8 会话、0 来源错误、3 个已知 fixture 诊断，第二写入者被拒绝 |

新建五组文本和 JSON golden：默认、tools、全部回复、完整轮次、多会话，共十个。生成命令 `go test ./cmd/asx -run TestRead -update -count=1`；没有重写 H 或 provider 的既有 golden。临时路径归一化，JSON 的中文用转义保存，实际查询/展示仍使用 UTF-8。

## 真实库人工验收

所有真实查询均经 `make dev-real-asx`，库为 `.local/dev/data-real/backfill/`。`read latest --here --json` 在当前项目目录执行；最大会话按存储正文 UTF-8 字节总量选择，不以源文件尺寸或轮次数代替。只读尺寸审计放在该目标的临时 RUNNER 中执行：SQLite mode=ro 聚合 items 后，仅在本地私有目录保存身份；后续目标运行对应 CLI。输出仅本地临时解析后删除，未保存正文或匹配值到报告。

计时使用 `/usr/bin/time -l`，只计 CLI 进程，不含 make 构建及前置尺寸审计。实际默认参数，JSON 输出：

| 查询 | wall time | 峰值 RSS | 输出字节 | 保留/省略轮次 | 输出中脱敏数 |
|---|---:|---:|---:|---:|---|
| latest + here | 0.09 s | 23.2 MiB | 35,745 | 15 / 62 | 各规则 0 |
| 最大 Claude（存储正文 13,741,479 字节） | 0.06 s | 30.2 MiB | 34,958 | 15 / 288 | 各规则 0 |
| 最大 Codex（存储正文 40,533,614 字节） | 0.03 s | 24.1 MiB | 31,711 | 7 / 74 | 各规则 0 |

上表的“输出中脱敏数”是旧规则下的结果。旧的赋值规则把字母数字值当作代码引用跳过，且 `GITHUB_TOKEN=` 这类复合键、冒号写法与 Bearer 都不匹配，因此计数为 0 不代表没有机密。修正后在同一库上重测（只统计次数）：最近 20 个会话默认读取各规则 0 次；最近 50 个会话加 `--tools --replies all` 且放宽预算后，赋值 22 次、Bearer 1 次。修正前的第一版规则在同一范围内有 7 次误伤（`*_FILE` 键的路径值、`*Source` 元数据键），已加入反例并排除；剩余命中按值形态抽查（只统计形态，不输出值）为长字母数字串，符合凭据特征。

三次均 changed=false，JSON 可解析，均不含 resume 字段。脱敏数只指最终展示内容，不表示整段历史没有匹配；所有规则另用伪造正例验证。

前后比较主数据库及应用文件的 SHA-256、大小、mtime，均未改变。SQLite WAL/SHM 元数据有变化，单列，不宣称整个数据目录冻结。CLI 读取链路不探测/读取真实 agent 文件；本轮未再次对真实 agent 目录做全目录哈希。

## 验证命令与限制

已运行：上述 golden 生成、各包定向测试、`make all`、真实库目标、隔离副本 `make stack-test` 及 `git diff --check`。未验证 GUI、MCP、文件改动事实、恢复命令、安装包或其他操作系统。

读取不是事务快照：元数据可见变化触发标记，窗口模式最多重试一次；同元数据的正文替换仍可能混合页，已由测试固定这一限制。metadata 会加载全部 Turns/Usage；正文页及待定助手消息也可能很大。窗口限制计费成本，并非进程内存硬上限。脱敏只覆盖指定高置信度形式，不保证发现所有机密；未联网、未运行任何 agent 程序。

## 本轮审核修复

修复三个已复现问题，未修改公开接口、Store/Service 契约或既有 golden：

| 问题与修复 | 新增回归测试 | 结果 |
|---|---|---|
| 赋值值域识别从通用 `Apply` 拆到 `assignmentMatches`；保留变量、成员、索引和调用表达式，完整单行引号支持反斜线转义并返回原始字节区间 | `TestAssignmentPreservesCodeReferences`、`TestAssignmentQuotedValuesAndOffsets`、`TestAssignmentBareCredentialsStillMatch` | 通过 |
| 不完整/跨行引号不产生局部赋值候选，避免短前缀遮住独立私钥规则的完整匹配 | `TestAssignmentDoesNotSuppressMultilinePrivateKeys` | 通过 |
| read 在参数解析前采用默认错误脱敏；只有合法解析完成后才允许 raw 运行时错误。先识别原始参数，再替换标准库诊断里的对应引用，避免引号转义破坏匹配；未知参数、非法数值（分离及等号形式）和错误前后出现 raw 都不会绕过用法错误脱敏 | `TestReadUsageErrorsAreRedactedBeforeConfiguration`；原有 `TestReadSubagentAndErrorRedaction` 验证合法 raw 的行为保留 | 通过 |
| `writeWindow(ctx, ...)` 专门负责窗口渲染，逐条检查取消；选择结束但尚未输出时也检查取消，不开始 JSON 文档或下一个会话 | `TestWindowCancellationDuringOutputStopsWithinTurn`（文本/JSON，3000 条单轮消息）、`TestWindowCancellationBeforeOutputLeavesEmpty` | 通过 |

针对审核问题的赋值、参数错误和轮内取消回归均已在修复前复现失败，修复后通过；另外补充了私钥规则重叠和输出前取消测试。未改变默认窗口、完整轮次、只读或 resume 排除范围。赋值脱敏仍是保守启发式：歧义裸标识符/成员引用不判为凭据，未闭合或多行字符串交给私钥/API key 等独立强格式规则，而不推断任意语言的值域。

本轮运行无缓存定向 race 测试、`make all` 和 `git diff --check`。本轮未重复真实库人工验收及 stack-test；上文真实库数字为这三项修复前的记录，不是修复后重新测量。取消发生后仍可能写出已有缓冲内容，返回错误且不保证完整 JSON；测试验证停止生成后续条目，而非回滚已写字节。未执行 commit/push。
