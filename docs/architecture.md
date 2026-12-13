# 仓库架构

接口与类型以代码为准，依赖规则以 `internal/archtest` 为准；本文只说明每个包负责什么、契约在哪。

## 包

| 包 | 负责 | 不做 | 契约 |
|---|---|---|---|
| `internal/model` | 统一数据模型，各层共享的唯一类型来源 | 不依赖任何项目内包 | 规则见 [data-model.md](data-model.md) |
| `internal/provider` | 适配器接口：来源单元与模式、清单、事件路由、归属、解析 | — | 文件型：`providertest.RunFile` |
| `internal/provider/<agent>` | 发现来源，从 cursor 增量解析为 `model.Batch`；数据库型（OpenCode）整读快照中的一个会话 | 不写库、不监听；不写任何文件（快照由 `snapshot` 做） | 同上 + golden 文件；数据库型的契约检查见 [provider.md](provider.md#opencode) |
| `internal/provider/all` | 已启用的 provider 清单；每个 provider 包一层保护，把方法中的 panic 转成带 agent 与方法名的错误，并透传被包装者实现的可选接口（`linefile.Cataloged`）；`Census` 按 agent 运行在同一保护下，记录目录与取类型函数中的 panic 也转成该 agent 的错误 | — | `guard_test.go`、`census_test.go` |
| `internal/provider/linefile` | 文件型 provider 共用的续读机制：偏移 + 前 4 KiB 哈希、只交付完整行、批次上限、`More` 探测、带校验和与状态结构指纹的 cursor 外壳；`Parse` 驱动（`Line` 报错记 `bad_record`，可选收尾）、有界前缀读取 `Head`（与 `Read` 共用读行循环，上限在这里）与归属驱动 `Identify`（经 `Head` 运行同一个 `Machine`）、zstd 解码器、记录目录 `Catalog`（类型 → 处理 / 忽略，目录外类型记 `unknown_record`）与可选接口 `Cataloged`、载荷内未登记值的诊断 `ReportUnknown`（一批内每种只记一次） | 不解释行内容、不定义 cursor 内容 | `linefile_test.go` + 各 provider 的 `RunFile` |
| `internal/provider/assemble` | 把解析结果组装成模型行的共用规则：记录时间转 UTC 毫秒（`Time`、`Millis`）；条目编号、工具文本按 `ToolTextLimit` 截断、字节数含隐藏内容、空正文只给用户消息留空串；轮次状态 `Turn`（待配对调用、已见条目 ID）与工具调用 / 结果配对（参数摘要按 `ArgSummaryLimit` 截断）；会话时间线 `Timeline`（轮次编号、开始 / 起点未知 / 结束、会话起止时间、续读一致性）；附件的默认媒体类型与大小上限 | 不决定轮次如何划分、哪条记录是哪种条目 | `assemble_test.go`、`timeline_test.go` + 各 provider 的 golden |
| `internal/provider/filesource` | 文件型 provider 的路径布局：安装检测、单元清单与监听根（`Inventory`）、事件路径到单元（`Route`）、单元状态（`Stat`）、路径到来源种类与模式（`Classify`/`KindOf`/`Mode`） | 不打开会话文件内容（版本探测由 provider 提供） | `filesource_test.go`（含用 `Layout` + `linefile.Parse` 组装的最小 provider 跑 `RunFile`） |
| `internal/snapshot` | 把会被原地修改的数据库文件（库与 `-wal`）复制为一致的快照：只用 `os.Open` 读来源，只写调用方给定的目录；来源未变时复用，变化时接替，`Close` 删除本进程的全部快照 | 不打开数据库、不认识任何 agent | `snapshot_test.go` |
| `internal/fswatch` | 报告目录变更，事件丢失时报 Overflow | 不解析、不过滤 agent | 实现自测 |
| `internal/store` | 存储接口，语义见 [store.md](store.md) | — | `storetest.Run` |
| `internal/store/sqlite` | SQLite 实现，拥有表结构及其版本；结构见 [store.md](store.md#sqlite-实现) | 不调用 provider | 同上 |
| `internal/projects` | 会话归属目录（按单元指纹缓存 `Identify`）、明确父子归属、已选文件夹覆盖判断、独立设置、提交时的范围栅栏（`Commit`） | 不解析正文、不操作 store、不校验批次内容 | `projects_test.go`、app 集成测试 |
| `internal/capture` | 采集调度：对账、去抖、按单元模式写入、重置、重试、并发；暂停/恢复；状态；写入前校验批次与归属一致、由 `Repo` 推导 `RepoID` | 不认识任何 agent 格式；不读路径配置（只收 `capture.Options`，由 `app` 从 `config` 映射） | [capture.md](capture.md)；用 `testkit`（含临时 SQLite 库）测，项目范围用实现 `capture.Scope` 的假对象测（`scope_test.go`） |
| `internal/readview` | agent 历史读取的选择、整轮预算窗口、脱敏与文本/JSON 展示 | 不解析命令引用、不打开数据库或 agent 文件 | 包内语义与并发变化测试 |
| `internal/redact` | 高置信度凭据形式的纯文本匹配及替换位置 | 不访问文件或网络，不负责截断 | 每条规则正反例与重叠测试 |
| `internal/export` | Markdown / JSON 流式导出、可移植输出类型与转换 | 不读 agent 文件、不拥有输出 writer | 包内语义与失败路径测试 |
| `internal/service` | App 与命令行的唯一数据入口：`Sessions`（只读查询，CLI 用）、`Projects`（只读刷新归属并读取已选范围，CLI 用）、`Capture`（CLI 修改项目范围并采集到空闲）、`Control`（采集控制，App 菜单栏用）、`Desktop`（桌面 WebView 唯一调用的门面，含项目选择与附件读取、另存；传输类型为 camelCase JSON，只含前端读取的字段）；新的界面功能在此加方法 | 不装配实现；另存只写用户选定且不在 agent 数据目录内的路径（目录清单由 `app` 从各 provider 的 `Detect` 注入） | `desktop_test.go` 固定桌面传输字段 |
| `internal/app` | 组合根：唯一认识具体实现的地方；生命周期与进程一致；数据目录写锁；创建并关闭快照目录（`<DataDir>/snapshots`） | 不含业务逻辑 | 集成测试 |
| `internal/config` | 路径与默认值 | — | — |
| `internal/repoid` | 仓库地址 → 规范化标识 | 不解析 SSH 别名 | 包内测试 |
| `internal/textindex` | 搜索唯一的分词与匹配语义（中文二元） | 不依赖数据库 | 包内测试；存储由 `storetest` 搜索用例约束 |
| `cmd/asx-app` | 桌面应用入口（Wails）；系统对话框服务 `Folders`（选项目文件夹）、`Files`（附件另存为） | 不自己写文件，另存交给 `service.Desktop` | — |
| `cmd/asx-census` | 开发命令：输出 `app.Census` 的记录类型统计 JSON，见 [dev.md](dev.md#命令) | 不打开数据库、不写任何文件 | `census_test.go`（`provider/all`） |
| `cmd/asx` | 参数校验、命令调度、文本及 JSON 展示；行为见 [client.md](client.md) | 不调用具体 store/provider/capture | 命令 golden 与集成测试；`make stack-test` |
| `frontend` | 前端产物内嵌；React/TypeScript/Vite 工程、Wails 桥接、项目选择与连续历史阅读（见 [frontend.md](frontend.md)、[desktop-ui.md](desktop-ui.md)） | — | — |

**测试支撑（只能被测试文件导入）**

| 包 | 用途 |
|---|---|
| `internal/store/storetest` | 存储契约套件 |
| `internal/provider/providertest` | 文件型适配器契约套件 + golden 工具 |
| `internal/testkit` | 假 provider（自身跑 `providertest`）、假 watcher、可卡住 Apply 的 store 包装、临时 SQLite 库；`Gate` 控制时序；用法见 [dev.md](dev.md#测试工具) |
| `internal/archtest` | 代码规则检查，理由见 [dev.md](dev.md#代码规则检查) |

## 关键不变量

- 只有 `app` 认识具体实现；其他包只依赖接口。
- 只有 `capture` 调用 `store.Writer`；`RepoID` 只由 capture 推导，provider 只记录原始 `Repo`。
- 桌面 WebView 只调用 `service.Desktop`；`Control` 只供 App 菜单栏调用，它和 `Sessions` 都不注册给 Wails；前端不读 `model`/`store` 的 Go 字段名。
- `model.Cursor` 只有产生它的 provider 能解读。

## 进程与生命周期

- **组合根**：`app.New` 获取数据目录的写锁，同一目录上的第二个 App 或开发运行器立即失败（`app.ErrInUse`），而不是交错写入。锁是 flock，进程退出时由操作系统释放，崩溃也一样。`Stop` 等待在途写入，再关闭数据库；`Core` 只用一次，重启就是新的 `Core`。采集运行错误目前直接打印到 stderr，尚未接入日志与诊断。
- **只读入口**：CLI 的查询命令通过 `app.OpenReadOnly` 装配 `service`，不获取写锁；SQLite 在只读打开时检查表结构版本，不匹配则提示由 App 或 `asx capture` 重建。`asx projects` 不带子命令时通过 `app.OpenProjects` 只读取设置并刷新归属，不打开派生库、不拿写锁；刷新 OpenCode 归属会在 `<DataDir>/snapshots` 下建本进程的库快照，返回的关闭函数删除它。`status` 的 agent 探测通过独立的 `app.Detect`，即使没有库也能运行。`export` 命令直接委托 `service.Export`。正文按条目页输出，元数据仍随轮次和用量条数增长；跨页不是事务快照。SQLite 自身的 WAL/SHM 协调文件可能因只读连接而变化，agent 文件仍严格只读；使用方式见 [dev.md](dev.md)。`app.OpenReadOnly` 从不启动采集；`app.Detect` 不打开派生库、不拿写锁、不启动采集；单个 agent 的探测失败留在它那一行，其他 agent 照常报告，只有取消是全局错误。
- **CLI 写入口**：`asx projects add/remove` 与 `asx capture` 通过 `app.OpenCapture` 得到完整 `Core`，与 App 一样先拿数据目录写锁，因此与 App 或另一个采集进程互斥（`app.ErrInUse`，CLI 提示先退出 App）。`service.Capture.UntilIdle` 启动引擎并等待变化通知（[capture.md](capture.md#状态与变化通知)），直到首次对账后空闲；`--watch` 之后等待中断信号，再由 `Core.Stop` 等待在途写入。CLI 不通知正在运行的 App：那需要进程间通道，与不开端口的约束冲突。
- **路径**：`ASX_AGENT_HOME`（agent 数据从这里发现，默认用户主目录）与 `ASX_DATA_DIR`（数据库与项目设置位置，默认 `~/.asx`）重定位 App 读写的一切。生产不设置，库在 `~/.asx`；开发环境（Makefile）只把 `ASX_DATA_DIR` 指向 `~/.asx-dev`，与生产读同一份 agent 数据（只读），从不碰生产库。相对路径会转为绝对路径。
- **文件监听**：FSEvents 原生延迟 200ms。原生串行队列负责全部发送；取消时先排空队列再关闭输出，回调不会与关闭竞争。队列饱和时牺牲一条路径换一个溢出标记，生产者从不等待消费者，丢失的路径由对账补回。sink 运行在串行回调队列上，不能同步调用 `Close`。
- **桌面服务**：`Desktop.SelectProjects` 保存范围并请求采集，返回表示范围已生效，不表示补采完成。`Desktop.Projects` 与 `Desktop.SelectProjects` 只返回已选目录：界面不显示项目归属与无法归属的来源，因此不为桌面计算它们（CLI 的 `asx projects` 经 `service.Projects` 显示）。`Desktop.Sessions` 按一个已选项目分页（`CwdUnder` 加只含主会话），项目未选时报错。`Desktop.Outline` 在服务内分页读完一个会话的用户输入，只返回每轮第一条输入截断后的前缀，供轮次目录使用，正文不出服务。`Desktop.Agents` 返回已登记 agent 的标识与展示名，由 `app` 从 provider 的 `Info` 生成。系统文件夹对话框不属于 service：由 `cmd/asx-app` 的 `Folders.Choose` 绑定提供，取消时返回空串。`Control` 只在 App 进程可用；`Sessions` 只需要 `store.Reader`，CLI 无需 App 也能用。

## 编译

```bash
make all                                          # frontend checks/build + Go vet/race/build，产物在 bin/
go test ./internal/provider/codex -update          # 重写 golden 文件
```

Go 1.26；macOS；Wails 需 cgo（Xcode 命令行工具）；最低 macOS 版本由 Makefile 的 `MACOS_MIN` 统一设置。

## 依赖

Go 版本以 `go.mod` 为准；前端精确版本与解析结果以 `frontend/package.json` / `frontend/package-lock.json` 为准。

| 依赖 | 为什么 |
|---|---|
| github.com/wailsapp/wails/v3 | 桌面应用与菜单栏，Go 原生 |
| modernc.org/sqlite | 纯 Go，免 cgo，含 FTS5；也用于只读打开 OpenCode 库的快照 |
| github.com/klauspost/compress/zstd | 流式读取 Codex 压缩会话，BSD-3-Clause |
| @assistant-ui/react / @assistant-ui/core | 消息 runtime、parts 与复制状态；0.15.38 / 0.3.38，MIT；接现有只读历史，不启用模型或云端适配器 |
| @assistant-ui/react-markdown | 官方 Markdown 消息 primitive，0.14.26，MIT；Markdown、代码块与表格渲染，与消息 runtime 同源 |
| remark-gfm / rehype-highlight | 表格、列表扩展与本地代码高亮，4.0.1 / 7.0.2，MIT；不解析原始 HTML，不执行代码 |
| radix-ui | 与 assistant-ui 一致的无障碍折叠原语，1.8.1，MIT；只用 Collapsible，复用 runtime 已需要的包 |
| react / react-dom | 桌面组件与渲染，19.3.1，MIT；不引入模型运行时 |
| typescript | 严格类型检查，7.0.2，Apache-2.0 |
| vite | 静态产物与测试组件构建，7.3.1，MIT；使用内置 TSX 转换，不需要 Babel/React 构建插件 |
| @types/react / @types/react-dom | 对应 React 类型，19.3.3 / 19.3.0，MIT |

## 包内划分

### capture

`engine.go` 负责公开控制和并发安全的状态快照，`scheduler.go` 的私有 `runState` 由 `Run` 单独拥有，负责监听、对账、队列及完成处理；`batch.go` 负责单批解析与事务提交。并发数从活动任务表推导，避免重复计数。

### provider

原则：机制相同且能用契约测试固定的，放公共模块；语义解释（轮次如何划分、用量如何计、输入如何分类）留在各自适配器。依赖单向：`model` ← `provider` ← 公共机制（`linefile` 与 `filesource` 并列，只依赖 `provider`；`filesource` 的契约测试借 `linefile.Parse` 组装最小 provider，所以分层规则允许它导入 `linefile`；`assemble` 只依赖 `model`）← 各适配器 ← `provider/all` ← `app`；`capture` 依赖 `provider` 接口和自己定义的 `Scope` 接口（`projects.Manager` 实现；capture 只借用 `projects.ErrExcluded` 与 `projects.Grant`），`projects` 只依赖 `provider/model`；适配器之间不互相导入（`archtest` 检查）。

公共部分：`provider`（接口）、`linefile`（文件续读、cursor 外壳与 `Parse` 驱动）、`filesource`（路径布局）、`assemble`（条目、工具配对与附件的组装规则）、`providertest`（契约）、`all`（登记），职责见上方包表，语义见 [provider.md](provider.md#接口语义)。一个文件型 provider 嵌入 `filesource.Layout`，`Parse` 交给 `linefile.Parse` 并实现 `linefile.Machine`，自己只写路径规则、记录目录和行的语义，归属由 `Machine.Identity` 从同一个状态读出；不适合的 agent 可以只用其中一层，直接实现 `provider.Provider`。刻意不共享：

- 轮次划分：Codex 有显式轮次 ID，Claude Code 靠父链与输入身份推断，合并只会增加分支开关；两者共用的只是轮次内的组装（`assemble.Turn`）。按开始与结束记录顺序划分的 DeepSeek、Kimi、Grok Build 共用 `assemble.Timeline`，它只提供开始、结束、新输入关闭这些动作，何时调用仍由 provider 决定；OpenCode 整读一个会话并保留全部轮次，不需要续读状态，所以不用它。
- 指针、JSON 取值等几行的小函数：至少三个适配器以相同行为使用时再抽取。时间解析例外，它承载“库中统一存 UTC 毫秒”的规则，放在 `assemble`。

适配器内部约定（Codex、Claude Code 已按此划分）：

| 文件 | 负责 |
|---|---|
| `<agent>.go` | `Info`、`filesource.Layout` 的路径规则（`Match` 给出来源种类，`Classify` 是路径到来源种类的唯一解释）、版本探测（读数据，不调用程序） |
| `parse.go` | `linefile.Machine` 实现：把行送入状态机，收尾批次 |
| `cursor.go` | cursor 内容（内嵌 `linefile.Checkpoint`）与内容校验 |
| `record.go` | 原始格式解码；未知类型不透明忽略（Codex 的记录类型较少，放在 `parse.go`） |
| 状态文件 | 该 agent 独有的语义 |
| `testdata/` 与测试 | 脱敏样例、golden、手写语义断言 |

Codex 状态文件：`state.go` 按轮次 ID 路由事件，`turn.go` 负责轮次内条目与工具关联，`usage.go` 负责两种用量流；结束事件、模型和用量与条目使用同一套轮次身份。zstd 解码作为 `linefile.Decoder` 传入。标题索引是另一种来源，`parse.go` 里的 `sessionIndex` 是它的状态机。

Claude Code 状态文件：`record.go` 另负责公共记录头与正文分类；`state.go` 的入口先统一继承父链上下文，再解释载荷，使忽略正文不丢失父链；`input.go` 负责普通/排队输入归一化、原生身份去重和建轮次，`state.go` 分开维护响应存储归属与父链输入上下文并产生用量，`blocks.go` 负责块身份及工具关联。版本探测每个文件只读前 64 行；每个批次只带每个会话和轮次的最终状态。

## 扩展

- **新增 agent**：实现 `provider.Provider`，包内按上文“包内划分”中 provider 的约定分文件，按 `AGENTS.md` 的 provider 规则测试（文件型通过 `providertest.RunFile`、`Coverage`，行格式再加记录目录与 `Catalog`，见 [provider.md](provider.md#接口语义)）；在 `provider/all` 登记；在 `archtest` 的 `provider/all` 规则中加入。桌面前端的 agent 名称来自 `Desktop.Agents`（即各 provider 的 `Info().DisplayName`），新 agent 不需要改前端即可显示名称；有官方品牌图标时在 `AgentIcon` 的图标表里按 agent 标识加一项并本地打包，否则不显示图标（见 [desktop-ui.md](desktop-ui.md)）。
- **新增界面功能**：在 `service` 加方法；桌面用的在 `Desktop` 上加，并给出 camelCase 传输类型，命令行继续用 `Sessions` 与 `export` 类型。
- **改表结构**：在 `store/sqlite` 升版本；派生数据重建，不做原地迁移。

## Desktop 前端

模块划分、数据所有权、外部边界与构建见 [frontend.md](frontend.md)。
