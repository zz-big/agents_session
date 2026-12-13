# J-P 验收报告

2026-11-29。用户要求实现连接项目并重启，授权范围为 J-P 项目发现、选择持久化、引擎限制与界面接线。无新依赖、schema 变更、parser 版本升级或 golden 重写。此前报告保留历史事实，本报告覆盖当前状态。

## 行为与职责

默认不选任何项目，后台对账与继续操作不绕过范围。候选发现只做受限元数据读取，不先采集所有正文；按规范化绝对目录精确匹配。范围保存至实际 DataDir/projects.json；保存失败不改变旧范围。清空停止未来采集，已有历史不删除；共享标题按已选会话过滤，新增选择重放标题索引，保留旧标题。

provider 解释可信原始身份与目录；projects 拥有归属目录、设置与授权代次，使用同一栅栏约束解析、提交、reset 和错误写入；capture 只调度。app 装配生产 NewScoped 并提供窄 ProjectService；frontend/bridge 校验 Wails 返回值；projects 页面拥有勾选草稿与保存状态，sessions 拥有分页阅读。没有第二份前端持久化采集设置，也没有失败后的示例成功。

本轮复用已注册 Get/Items/Search 读取服务，不落地独立 DesktopRead facade；工具结果只按显式位置关联。实际页面候选目录完整，子会话是现有全局有界分页的已选目录投影，不是每目录独立分页。全局搜索保留对既有历史的访问。

## 自动验收

| 项目 | 已存在的命名测试 |
|---|---|
| 发现不解析、无选择不放行 | TestDiscoveryDoesNotParseOrAuthorize；TestProjectSelectionDefaultEmptyAndSharedTitleBackfill |
| 精确目录、重启、清空 | TestExactSelectionPersistenceAndClear；TestProjectSelectionDefaultEmptyAndSharedTitleBackfill |
| 保存失败、损坏、未知、取消 | TestSaveFailureAndCorruptionNeverExpandAuthorization；TestUnknownSelectionAndCancellationAreExplicit；TestProjectUnknownSourceNeverFallsBackToCapture；TestProjectSettingsCorruptionFailsStartupWithoutRebuildingHistory |
| 进行中提交与旧任务 | TestSelectionCommitFenceAndStaleLease |
| 共享标题与跨会话冲突 | TestSharedTitlesOnlySelectedSessionsAndOwnershipConflict；TestProjectSelectionDefaultEmptyAndSharedTitleBackfill |
| 受限探测与可信元数据 | TestMetadataProbeBoundsAndCancellation；TestMetadataProbeDoesNotAuthorizeAnIncompleteRecord；TestProjectMetadataCompressionAndOwnHeader；TestMissingChildCwdReturnsExplicitParentIdentity；TestProjectProbeIgnoresOpaqueAndMainFileSidechainMetadata；TestDetectVersionDoesNotReadAnOversizedRecord |
| 只读来源 | 原有各文件 provider 的 providertest.RunFile 冻结检查，新增覆盖 DescribeProject |
| 传输与阅读 | frontend/tests/desktop.test.mjs 的 5 项外部边界测试，现有历史控制器、工具关联、取消/重试及组件检查继续运行 |

执行 PATH 选择已有 Homebrew Node 后运行 make all：前端类型检查、37 项前端测试、构建、Go vet、全库 race 测试与二进制构建通过。git diff --check 通过。

make stack-test 在独立临时工作副本执行：显式选择假数据目录后采集，9 个来源、8 个会话、0 个来源错误；标题、正文、子会话及 queued_command 搜索通过，第二写进程被拒绝。没有清理当前工程的已有开发数据库，也没有读取真实 agent 数据或运行 agent 程序。

附加修复：未结束的元数据行不提供采集授权；新增回归先在修复前失败，再验证通过。现有 late-turn app fixture 在装配时补充假 Cwd，以满足明确选择前提；其语义断言保持不变，原 provider fixture/golden 没有修改。

## 人工检查与限制

重启步骤：等待完整构建结束 → 对旧开发 App 发 SIGINT 并等待退出 → 用相同隔离假主目录及数据目录启动新 bin/asx-app → 检查进程和资源加载日志。结果见本报告末尾的启动记录。

本轮未进行 GUI 点击和截图验收，弹窗焦点、复选/保存点击、窄窗口布局与颜色需在桌面实际检查；自动化边界测试不等同于人工点击。没有验证大规模真实来源的首次发现耗时，没有改变真实采集设置。完整 J1/J2、精确目录内分页、独立读取 facade、Markdown 与统计/诊断/导出页面未因此完成。

启动记录：旧进程收到 SIGINT 后正常输出 Quitting application 并退出；新进程持续运行，日志确认首页及最新打包 JS/CSS 资源加载。未从日志推断用户已经完成勾选，也未代替用户保存当前开发环境的采集范围。
