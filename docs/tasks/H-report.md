# H：只读 CLI 实现与验收

2026-11-08。七个命令 `list/search/show/stats/export/status/doctor` 已实现，正文分页输出，命令与导出都有独立语义断言。无新增依赖，无版本升级；未提交。

## 先修正的规范

修订 [H-cli.md](H-cli.md)，使实现权限与验收要求一致：

- 将原先未实现的 `internal/export` 纳入 H；允许 SQLite 只读打开检查版本、`app.OpenReadOnly` 提供缺库提示；Store 只读接口在审核中有两处最小变更（见“接口变更”），其余查询接口与共享契约不变。
- 静态只读检查覆盖 CLI 和 export，仅 `cmd/asx/main.go` 可以访问进程参数、退出及标准流；其他文件继续禁止写文件、进程和网络。
- 明确空搜索 JSON、缺库 doctor 的退出码、各命令分页参数、导出 JSON 别名，以及参数校验先于配置/数据库访问。
- 明确未知与零的区别：stats 与 show 都输出“已知小计 + 缺该项的轮次数”，没有任何轮次提供某项时小计为 null；不推测完整总量。
- 修正固定内存承诺：正文逐页，元数据随轮次/用量增长，单条超大正文仍可超页上限；跨页不是事务快照，中途失败可留下部分输出。
- 澄清 SQLite 只读与文件冻结的区别：不作逻辑写入、不建应用文件、不碰写锁，但派生库自己的 WAL/SHM 协调文件可能变化；agent 文件仍严格只读。没有用 immutable 绕过实时 WAL。

## 实现职责

| 路径 | 责任 |
|---|---|
| `cmd/asx/main.go`、`run.go` | 进程入口、依赖装配、退出码、连接及输出收尾 |
| `cmd/asx/options.go`、`filters.go` | 唯一参数解析和过滤映射；业务处理只接收类型化查询 |
| `cmd/asx/query.go`、`show.go`、`inspect.go` | 列表/搜索/统计、时间线折叠、状态/诊断 |
| `cmd/asx/output.go` | 展示、时间、定宽截断、安全引用的下一页命令 |
| `internal/export/export.go`、`view.go` | Markdown/JSON 导出、共享输出转换；不读取 agent 文件、不关闭调用者 writer |
| `internal/app/detect.go` | 不依赖库与采集生命周期的探测，单 provider 错误保留为 finding |
| `internal/store/sqlite/sqlite.go` | 只读连接拒绝不兼容版本，不迁移/重建 |

公开新增：`app.Detect` 的普通值类型、export 输出类型与 `export.Walk`（分页遍历，翻页前先刷新输出），以及“接口变更”中的 store 方法；原有 `export.Write` 从占位实现改为工作实现。`model`、表结构、provider 契约均未改动；只读检查例外严格限制在入口文件。

## 自动验收

测试数据库通过真实 capture 链路采集现有脱敏 Codex 与 Claude Code fixtures，写入临时目录。大分页用例使用生成的 memstore 数据，不保存巨型 golden。

| 验收项 | 测试 | 结果 |
|---|---|---|
| 七命令 JSON 契约、空结果、时区、独立数量/用量断言 | `TestCommandJSONContracts` | 通过 |
| 搜索按会话分组、cursor 跨页无重复、列表分页、子会话过滤 | `TestPagingFiltersAndTextGroups` | 通过 |
| 原生双字中文查询及命中摘要 | `TestCommandJSONContracts` | 通过 |
| 轮次选择、推理默认折叠/full、工具成功/失败/待定 | `TestCommandJSONContracts` | 通过 |
| 未知模型、未知费用、按轮次覆盖的用量小计、导出委托一致 | `TestCommandJSONContracts` | 通过 |
| stats 小计：全部未知为 null，部分已知保留真实 0，输入/输出分别判断 | `TestStatsSubtotalsDistinguishUnknownFromZero`、`storetest` 的 stats 用例（m2 组只有输出） | 通过 |
| show 小计：没有用量的轮次计入缺失轮次数 | `TestShowTotalsCountTurnsWithoutUsage` | 通过 |
| 输出失败后不再读后续页（含页小于输出缓冲的情形） | `TestWriteFailureStopsReadingPages`、`TestShowWriteFailureStopsReadingPages` | 通过 |
| 状态计数与出错来源不读 cursor | `storetest` 的 "counts and source errors match the stored records"（sqlite、memstore） | 通过 |
| 用法错误退出 2，校验不访问配置/数据库，帮助不需库 | `TestUsageErrorsBeforeDatabaseAccess` | 通过 |
| 共享过滤、日期边界、参数顺序、`--`、limit 上限 | `TestFilterDateAndFlagOrder` | 通过 |
| 六个查询/导出命令缺库退出 1，doctor 检测继续/退出 0，不建文件 | `TestReadOnlyMissingDatabaseAndRuntimeErrors` | 通过 |
| 未知会话/轮次、坏 cursor 退出 1 且 stdout 为空；七命令不改主库/应用文件 | `TestReadOnlyMissingDatabaseAndRuntimeErrors` | 通过 |
| 不创建缺失的数据目录 | `TestMissingDataDirectoryStaysMissing` | 通过 |
| 六命令版本不匹配退出 1 且提示重建；doctor finding；文件不改 | `TestSchemaMismatchIsReadOnlyAndDoctorFinding`、`sqlite.TestReadOnlyRejectsSchemaMismatch` | 通过 |
| 损坏数据库不阻止 agent 探测 | `TestCorruptDatabaseDoctorContinuesDetection` | 通过 |
| writer 失败及取消传播 | `TestOutputFailureAndCancellation`、`TestExportFailuresAndCancellation`、`TestCancellationDuringFinalFlush` | 通过 |
| 超过一页的 show/export 完整有序，未知与零保留 | `TestShowStreamsLargeSession`、`TestJSONStreamsEveryPageAndPreservesUnknown` | 通过 |
| 独立导出断言：正文、元数据、UTC、工具关联、零耗时/费用 | `TestPortableJSONToolAndMetadata`、`TestMarkdownIncludesStoredBodiesAndUsage` | 通过 |
| 后续页读失败能返回错误 | `TestExportFailuresAndCancellation` | 通过 |
| App 持有写锁时可读，能看到后续 WAL 提交 | `TestReadsCommittedWALWithoutTakingWriteLock` | 通过 |
| 探测不建库、不启动采集，单 provider 错误隔离 | `app.TestDetectWithoutDatabaseOrCapture`、`app.TestDetectReportsOneProviderFailure` | 通过 |
| CLI 只读权限不泄漏，写操作仍被拒绝 | `TestCLIEntryPermissionsStayScoped`、`TestAgentDataIsReadOnly`、`TestReadOnlyCheckerRejectsWrites` | 通过 |
| 全仓 vet、race 测试及产品构建 | `make all` | 通过 |
| 假主目录全链路及写锁竞争 | 隔离工作副本运行 `make stack-test`，不清理现有开发数据 | 通过：9 来源、8 会话、0 来源错误、3 个已知 fixture 诊断，第二写入者被拒绝 |

新增八个 CLI JSON golden（七命令及空搜索），没有重写 provider golden。临时路径、数据库分配大小分别归一化为假路径和固定值；JSON 中中文以 Unicode 转义保存，实际输出及中文查询使用原生字符。它们用于固定输出契约，独立语义断言防止仅对同一实现自证。

## 真实库人工验收

全部 CLI 调用通过 `make dev-real-asx ARGS="..." RUNNER="/usr/bin/time -l"`。数据库为项目内 `.local/dev/data-real/backfill/`，原始输出仅在本地临时保存、解析后删除，不写入本报告。时间和 RSS 是 CLI 进程数据，不包括 make 编译。

步骤：先记录主库及目录内应用文件的 SHA-256、大小、mtime；分别运行 list、中英文 search、stats、status、doctor；用 Claude 列表遍历全部 18 个会话，通过 `show --full --json` 累加存储正文 UTF-8 字节数选择最大会话，再测默认 show；对小会话分别导出 JSON/Markdown，检查成功退出与非空输出，JSON 额外做解析验证；最后复查文件状态。

| 命令 | wall time | 峰值 RSS | 结果 |
|---|---:|---:|---|
| `list --json` | 0.12 s | 21.2 MiB | 正常分页 |
| `search 解析 --json` | 0.02 s | 21.7 MiB | 当前页 100 命中，摘要含原生中文 |
| `search error --json` | 0.16 s | 21.3 MiB | 当前页 100 命中 |
| `stats --by day --json` | 0.26 s | 32.4 MiB | 日期分组正常 |
| `status --json` | 0.59 s | 20.4 MiB | 2,515 会话、3,194 来源、0 来源错误、0 诊断 |
| `doctor --json` | 0.11 s | 20.6 MiB | 两类 agent 探测及库读取成功；Codex 版本为 unknown（未查原因） |
| 最大 Claude 会话的默认 `show` | 0.06 s | 28.4 MiB | 完成输出，折叠正文；输出约 1.63 MiB |
| 小会话 `export --format json` | 0.11 s | 16.8 MiB | 有效单文档 JSON |
| 小会话 `export --format markdown` | <0.01 s（计时精度） | 16.5 MiB | 退出 0、非空文本 |

最大会话按**已存储正文量**选择，共 13,741,479 字节；不是按源文件大小选择。所有测试期主库内容、大小和 mtime 及应用文件均未变化；SQLite WAL/SHM 元数据确有变化，已单列，不宣称整个数据目录逐字节冻结。人工验证没有再次对真实 agent 目录做全目录前后哈希；源文件只读由现有 provider 契约和静态检查约束。

## 命令与边界

运行：`go test -race ./cmd/asx ./internal/export ./internal/store/sqlite ./internal/app ./internal/archtest`、`make all`、隔离副本 `make stack-test`、上述 `make dev-real-asx` 人工命令、`git diff --check`。新增 CLI golden 初次使用 `go test ./cmd/asx -update` 生成，此后正常测试核对。

未验证 GUI（H 不实现页面）、外部发布或安装包、Windows/Linux。没有更改采集解析器或费用计算。没有执行 commit/push。

内存和一致性限制：show/export 的元数据随轮次/响应数增长，单条大正文仍需加载；status/doctor 只读计数与出错来源；doctor 的诊断和出错来源都受 `--limit` 限制。跨页读取沿用 store keyset 契约，不是全会话一致快照；需要静态导出时应先暂停并等待当前采集批次结束。详见 [H-cli.md](H-cli.md)、`internal/store/store.go`。

## 接口变更

均为最小变更，各有契约或语义测试，并在 `internal/store/store.go` 的注释中写明：

- `store.Reader` 新增 `Counts` 与 `SourceErrors`，`service` 透传。理由：status/doctor 原先经 `ListSources` 读出全部来源状态（真实库 cursor 合计 37 MB），status 还为计数读出全部诊断，最大 RSS 87.4 / 84.7 MiB；改后 20.4 / 20.6 MiB，计数不变。`ListSources` 仍只供采集。
- `store.StatsRow` 的 `UnknownTokens` 拆为 `UnknownInputTokens`、`UnknownOutputTokens`。理由：合并计数把“有输出无输入”的轮次当作已知，CLI 会输出输入小计 0。CLI JSON 字段相应为 `unknown_input_turns`、`unknown_output_turns`。
- show 的用量小计改为按选中轮次判断覆盖（`known` + `unknown_turns`），不再只看已有用量行；没有用量的轮次此前会被静默忽略。

stats、show 的 golden 仅因上述字段变化重写；其他 golden 未变。由于价格表尚未接入，费用小计目前全部为 null。
