# Step 1 实现与验收

本轮实现 Codex 普通 / zstd 会话到本地 SQLite 的采集链路。所有数据库集成检查使用临时 Home、DataDir；本机原始会话仅只读抽样结构与用量关系。未修改 agent 配置，未提交或推送。

| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| Store 字段、覆盖、归属重置、过滤排序、数据隔离、取消写入 | `sqlite.TestContract` → `storetest.Run` 全部子测试 | pass |
| Apply 中途失败，数据与游标一起回滚 | `sqlite.TestApplyRollsBack` | pass |
| ReadOnly 缺库失败、拒绝写入、读取 RW 的提交 | `sqlite.TestReadOnlyAndReopen` | pass |
| Schema 版本不匹配重建 | `sqlite.TestSchemaVersionRebuild` | pass |
| FTS 替换与来源重置一致 | `sqlite.TestFTSReplacementAndSourceReset` | pass |
| UTC 毫秒时间；指纹保留文件系统精度 | `sqlite.TestTimestampPrecision` | pass |
| Provider 发现、分批、追加、半行、确定性、游标重置 | `codex.TestFileContract` → `providertest.RunFile` 全部子测试 | pass |
| 手工语义：真实用户输入、轮次、助手文本、用量去重、工具反序关联、pending、父子关系、加密长度 | `codex.TestSemanticsAndGolden` | pass |
| 普通与压缩结果相同、路径替换无重复 | `codex.TestCompressedAndPlainReplacement` | pass |
| 超过 1 MB 的完整行 | `codex.TestLargeLine` | pass |
| 任意损坏游标不 panic | `codex.FuzzCursor`；5 秒、2 workers，约 36 万次执行 | pass |
| FSEvents 创建、追加、重命名、取消、重复周期 | `fswatch.TestWatchCreateAppendRenameAndCancel` | pass |
| 根外变更不通知、原生丢失标记、消费者过慢 | `fswatch.TestOutsideRoot`、`TestNativeOverflowFlags`、`TestOverflowDoesNotBlock` | pass |
| 首次补齐、不变来源不解析 | `capture.TestInitialCaptureAndUnchangedReconcile` | pass |
| 退出等待已开始的提交；新引擎继续 | `capture.TestStopCommitsParkedBatchAndRestart` | pass |
| 同源串行、全局并发上限、最近来源优先 | `capture.TestGlobalLimitAndSourceSerialization`、`TestMostRecentSourceFirst` | pass |
| 暂停、恢复、去抖、Overflow、定时对账 | `capture.TestPauseAndResume`、`TestDebounceAndOverflow`、`TestPeriodicReconcile` | pass |
| 重写 / 版本变化重建、删除保留 | `capture.TestResetRewriteVersionAndDeletedSource` | pass |
| 来源错误隔离和重试、重复 Reset 报错、未安装重检、存储失败 | `capture.TestSourceErrorRetriesWithoutAffectingOtherSources`、`TestRepeatedResetBecomesSourceError`、`TestUninstalledProviderIsRechecked`、`TestStoreFailureStopsEngine` | pass |
| 诊断记录首次观察时间且追加后保持不变 | `capture.TestDiagnosticFirstSeenTime` | pass |
| 解析期间再次追加不会丢失通知 | `capture.TestAppendDuringParseIsReconciled` | pass |
| E.1 主 / 子会话真实组件采集 | `app.TestInitialCaptureAndParentLink` | pass |
| E.2 仅监听触发的实时追加、半行补全 | `app.TestLiveAppendAndPartialLine` | pass |
| E.3 新 Core 接着读已停机时追加的内容 | `app.TestRestartResumes` | pass |
| E.4 / E.8 中断补齐、Stop 等待提交、退出后只读 | `app.TestStopWaitsForCommitAndInterruptedBackfill`、`TestPauseResumeAndStopReadOnly` | pass |
| E.5 / E.6 / E.9 重写、删除保留、诊断跨重启去重 | `app.TestRewriteDeletionAndDiagnosticDedup` | pass |
| E.7 暂停 / 恢复集成 | `app.TestPauseResumeAndStopReadOnly` | pass |
| E.10 子进程 SIGKILL 后重启，与干净采集内容和游标相同 | `app.TestCrashRecovery` | pass |
| E.11 普通文件变为压缩文件后结果不变 | `app.TestCompressionReplacement` | pass |
| GUI 启动 | 临时 App 包启动，窗口显示 `Frontend not built yet.` | pass |
| 关闭窗口与重新打开 | Cmd+W 后无可见窗口；重新打开 App 后窗口恢复 | pass |
| App 菜单 Quit 退出 | 点击 `asx → Quit asx`，随后检查目标进程已不存在 | pass |
| 菜单栏托盘图标、托盘 Open / Quit | 用户手动：`make dev-app` 启动后，在菜单栏托盘点 Open 打开窗口、点 Quit 退出 | pass |

Commands run:

- `make all`：vet、全仓库 race 测试、App / CLI 编译通过。
- `go test ./internal/provider/codex -update`：首次生成三份 golden；对应语义断言独立验证。新建行为包含仅采集完成条目流、用量去重、工具关联与推理字节元数据。
- `go test ./internal/provider/codex -run '^$' -fuzz FuzzCursor -fuzztime 5s -parallel 2`。
- `git diff --check`。

Interface changes: none。冻结的类型、契约套件和分层规则未修改。App 生命周期增加内部同步，重复 Start / Stop 不会重复运行或关闭。

Open issues / verification limits:

- 桌面窗口、Cmd+W 关闭、App 菜单退出、托盘 Open / Quit 均已验收（托盘由用户手动验证）。本机全部历史的性能已在存储重做后实测，见 `docs/architecture.md`。
- zstd 来源每批从解压流开头跳过已消费字节，内存有界，但大压缩文件的小批量补齐会重复解压；默认批量为 4 MiB，完整数据集的耗时应在计划任务 7 实测。
- 原始推理流只为对应的完成条目补充加密长度；没有完成条目的原始推理不独立生成条目，遵守单一条目流策略。
- 真实数据格式观察范围为本机 0.118–0.16x；以后 CLI 的格式变化需要补样例并升级解析器版本。

## 审核后修复

修复审核确认的五类缺陷，接口和冻结的契约套件保持不变。

| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| 继承元数据不提前生成父会话；分批 / 追加 / 压缩结果一致 | `codex.TestFileContract/header`、`TestSemanticsAndGolden/header`、`TestCompressedAndPlainReplacement/header` | pass |
| 子文件不覆盖真实父会话；重启及整读结果一致 | `app.TestInheritedMetadataDoesNotOverwriteParent` | pass |
| 秒级轮次时间和毫秒级条目时间分别转换 | `codex.TestSemanticsAndGolden/header` | pass |
| 缺失 / null 保持 nil，已知的 0 保留 | `codex.TestSemanticsAndGolden/header` | pass |
| 长助手正文和用户输入完整；工具输出有界且保留原长度 | `codex.TestLargeLine`、`TestLongPromptAndToolOutputPolicy` | pass |
| 来源之间去抖互不延后 | `capture.TestDebounceSourcesHaveIndependentDeadlines` | pass |
| 持续写入最迟在四个去抖周期后进入队列 | `capture.TestContinuousEventsHaveBoundedWait` | pass |
| 无关文件持续通知期间仍能启动目标来源解析 | `capture.TestUnrelatedEventsDoNotDelayCapture` | pass |

解析器版本及 cursor 编码版本由 1 升至 2。可读取的既有来源会按现有版本变化规则重建，修正已存储的错误结果；只有头部、没有轮次活动的文件暂不生成可列出的会话。原始文件已删除时仍遵循保留派生数据的既有规则。

Golden 更新：新增 `header.golden.json`，覆盖继承头、两种时间单位及未知用量；`recent.golden.json` 的工具调用 `Bytes` 改为包含名称和参数的完整文本字节数，与其实际存储文本一致。其他既有 golden 行为未改。

本轮验证：`make all`、provider 与 capture / app 的针对性测试、`git diff --check` 均通过；新版游标重新运行 5 秒 fuzz。GUI 验收进展见下文；完整数据集性能验证仍未执行。


## GUI 验收记录

使用本地提交 `50e00ea` 的桌面入口，在临时目录构建 `.app` 包。Go overlay 仅将 `config.Default` 的 Home 指向临时目录；产品源码、Wails 窗口和菜单代码未改，未使用真实 Home 或现有采集库。该方式验证当前桌面入口，不等同于正式发行包验收。

- 临时 Home 写入脱敏 `old.jsonl` 样例；启动窗口可见，当前内容为前端占位页。
- Cmd+W 后自动化报告没有可见窗口；重新打开 App 后窗口恢复。
- 点击 App 菜单 `asx → Quit asx`，随后按临时可执行文件路径检查进程，确认已经退出。
- 退出后以 SQLite `mode=ro` 打开临时数据库：`integrity_check=ok`，1 个来源、1 个会话、1 个轮次、2 个条目、1 条用量，来源错误数为 0。
- 托盘图标与托盘菜单未验证：当前自动化没有暴露托盘入口，尝试访问 SystemUIServer 超时。不能将 App 主菜单退出替代为托盘 Quit 已通过。

托盘图标、托盘 Open 和 Quit 随后由用户手动验证通过。

验收库查看位置：按用户要求，通过 SQLite backup 将上述样例库复制到工程内 `.local/acceptance/asx.db`；完整性检查通过。`.local/` 只在本地的 `.git/info/exclude` 中忽略，不进仓库的 `.gitignore`。该文件是样例快照，尚非真实历史全量采集库。


## 轮次状态与读取内存整理

本轮不变更公共接口、不新增依赖；按开发阶段策略，不做旧库或旧游标兼容。未重置现有开发库。

| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| 迟到结果仍关联原 pending 调用，重复通知不新增条目 | `codex.TestLateTurnEvents` | pass |
| 结束、模型、用量和推理元数据按各自轮次更新 | `codex.TestLateTurnEvents` | pass |
| 迟到场景的分批、逐步追加、损坏游标和只读来源 | `codex.TestLateTurnEvents` 中的 `providertest.RunFile` | pass |
| pending 工具跨 SQLite 持久化 / 重启完成；按模型统计正确 | `app.TestLateTurnEventsAcrossRestart` | pass |
| 长正文搜索摘要保持顺序和长度限制 | `sqlite.TestSearchSnippetsFromLargeTexts`；既有搜索 / 分页契约 | pass |
| 引擎运行状态重构保持暂停、并发上限和退出提交行为 | 既有 `capture` Gate 测试及 `app.TestCrashRecovery` | pass |

结构调整：按 `turn_id` 聚合轮次状态，删除 `late()` 的临时状态替换；完成的工具不再保留参数状态，只保留去重 ID。引擎队列和监听生命周期由私有 `runState` 拥有，活动任务表兼作唯一并发计数。搜索扫描逐条生成摘要，保持每个表一次批量查询。

Golden：仅新增 `late.golden.json`，记录修正后的迟到事件行为；既有 golden 未改变。测试先复现了旧轮次保持 open 的失败，再通过修复转为通过。

验证范围不含真实 agent 数据；未执行 GUI 或全量数据性能验收。搜索内存验证为结构检查和长文本功能测试，未测严格峰值；单条超大文本和大量轮次状态仍有各自的内存成本。

本轮命令结果：`make all` 通过（含 race 与新增只读检查）；当前源码的隔离副本中 `make stack-test` 通过；`go test ./internal/provider/codex -run '^$' -fuzz FuzzCursor -fuzztime 5s -parallel 2` 通过，约 31 万次执行；`git diff --check` 通过。并行新增的只读规范、Provider 契约和任务 F 文件均未由本轮修改。
