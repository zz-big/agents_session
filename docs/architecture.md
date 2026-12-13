# 仓库架构

接口与类型以代码为准，依赖规则以 `internal/archtest` 为准；本文只说明每个包负责什么、契约在哪。

## 包

| 包 | 负责 | 不做 | 契约 |
|---|---|---|---|
| `internal/model` | 统一数据模型，各层共享的唯一类型来源 | 不依赖任何项目内包 | 规则见 [data-model.md](data-model.md) |
| `internal/provider` | 适配器接口 | — | 文件型：`providertest.RunFile` |
| `internal/provider/<agent>` | 发现来源，从 cursor 增量解析为 `model.Batch` | 不写库、不监听 | 同上 + golden 文件 |
| `internal/provider/all` | 已启用的 provider 清单 | — | — |
| `internal/provider/linefile` | 文件型 provider 共用的续读机制：偏移 + 前 4 KiB 哈希、只交付完整行、批次上限、`More` 探测、带校验的 cursor 外壳 | 不解释行内容、不定义 cursor 内容 | `linefile_test.go` + 各 provider 的 `RunFile` |
| `internal/fswatch` | 报告目录变更，事件丢失时报 Overflow | 不解析、不过滤 agent | 实现自测 |
| `internal/store` | 存储接口 | — | `storetest.Run` |
| `internal/store/sqlite` | SQLite 实现，拥有表结构及其版本 | 不调用 provider | 同上 |
| `internal/projects` | 项目候选、明确父子归属、独立设置与授权栅栏 | 不解析正文、不操作 store | `projects_test.go`、app 集成测试 |
| `internal/capture` | 采集调度：对账、去抖、重置、重试、并发；暂停/恢复；状态；写入前统一由 `Repo` 推导 `RepoID` | 不认识任何 agent 格式；不读路径配置（只收 `capture.Options`，由 `app` 从 `config` 映射） | [capture.md](capture.md)；用 `testkit` + `memstore` 测，项目范围用实现 `capture.Scope` 的假对象测（`scope_test.go`） |
| `internal/readview` | agent 历史读取的选择、整轮预算窗口、脱敏与文本/JSON 展示 | 不解析命令引用、不打开数据库或 agent 文件 | 包内语义与并发变化测试 |
| `internal/redact` | 高置信度凭据形式的纯文本匹配及替换位置 | 不访问文件或网络，不负责截断 | 每条规则正反例与重叠测试 |
| `internal/export` | Markdown / JSON 流式导出、可移植输出类型与转换 | 不读 agent 文件、不拥有输出 writer | 包内语义与失败路径测试 |
| `internal/service` | App 与命令行的唯一数据入口：`Sessions`（只读查询，CLI 用）、`Control`（采集控制）、`Desktop`（桌面 WebView 唯一调用的门面，含项目选择；传输类型为 camelCase JSON，只含前端读取的字段）；新的界面功能在此加方法 | 不装配实现 | `desktop_test.go` 固定桌面传输字段 |
| `internal/app` | 组合根：唯一认识具体实现的地方；生命周期与进程一致；数据目录写锁 | 不含业务逻辑 | 集成测试 |
| `internal/config` | 路径与默认值 | — | — |
| `internal/repoid` | 仓库地址 → 规范化标识 | 不解析 SSH 别名 | 包内测试 |
| `internal/textindex` | 搜索唯一的分词与匹配语义（中文二元） | 不依赖数据库 | 包内测试；存储由 `storetest` 搜索用例约束 |
| `cmd/asx-app` | 桌面应用入口（Wails） | — | — |
| `cmd/asx` | 参数校验、命令调度、文本及 JSON 展示 | 不调用具体 store/provider、不启动采集 | 命令 golden 与集成测试 |
| `cmd/asx-dev` | 开发工具：无界面采集、状态、搜索；不发布 | — | `make stack-test` |
| `frontend` | 前端产物内嵌；React/TypeScript/Vite 工程、Wails 桥接、项目选择与连续历史阅读（见 [desktop-ui.md](desktop-ui.md)） | — | — |

**测试支撑（只能被测试文件导入）**

| 包 | 用途 |
|---|---|
| `internal/store/storetest` | 存储契约套件 |
| `internal/provider/providertest` | 文件型适配器契约套件 + golden 工具 |
| `internal/memstore` | 内存存储，存储语义的参考实现；自身跑 `storetest` |
| `internal/testkit` | 假 provider（自身跑 `providertest`）、假 watcher、可卡住 Apply 的 store 包装；`Gate` 控制时序 |
| `internal/archtest` | 分层依赖（生产代码与测试代码分开）、代码中无中文 |

## 关键不变量

- 只有 `app` 认识具体实现；其他包只依赖接口。
- 只有 `capture` 调用 `store.Writer`；`RepoID` 只由 capture 推导，provider 只记录原始 `Repo`。
- 桌面 WebView 只调用 `service.Desktop` 与 `service.Control`；`Sessions` 不注册给 Wails，前端不读 `model`/`store` 的 Go 字段名。
- `model.Cursor` 只有产生它的 provider 能解读。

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
| modernc.org/sqlite | 纯 Go，免 cgo，含 FTS5 |
| github.com/klauspost/compress/zstd | 流式读取 Codex 压缩会话，BSD-3-Clause |
| @assistant-ui/react / @assistant-ui/core | 消息 runtime、parts 与复制状态；0.15.38 / 0.3.38，MIT；接现有只读历史，不启用模型或云端适配器 |
| @assistant-ui/react-markdown | 官方 Markdown 消息 primitive，0.14.26，MIT；替换自写纯文本展示 |
| remark-gfm / rehype-highlight | 表格、列表扩展与本地代码高亮，4.0.1 / 7.0.2，MIT；不解析原始 HTML，不执行代码 |
| radix-ui | 与 assistant-ui 一致的无障碍折叠原语，1.8.1，MIT；只用 Collapsible，复用 runtime 已需要的包 |
| react / react-dom | 桌面组件与渲染，19.3.1，MIT；不引入模型运行时 |
| typescript | 严格类型检查，7.0.2，Apache-2.0 |
| vite | 静态产物与测试组件构建，7.3.1，MIT；使用内置 TSX 转换，不需要 Babel/React 构建插件 |
| @types/react / @types/react-dom | 对应 React 类型，19.3.3 / 19.3.0，MIT |

SQLite：一个写连接加一组只读连接（WAL），界面查询不等采集提交，慢查询也不拖住写入；写事务内每种语句只预编译一次。每类记录一张带真实列的表，行上记录产生它的来源的整数 ID（重置来源时按它删除）；过滤、排序、分页、统计汇总都在 SQL 里完成。搜索用不存副本的 FTS5 表（条目、标题各一张），文本只在记录表里存一份；工具结果只索引开头 2KB。实测本机全部 Codex 数据：库 1.5GB（其中条目原文 1.2GB），常用词搜索 60–250ms（不含进程启动）。Codex 与 Claude Code 全量冷启动：3 分 23 秒、库 1.7GB、平均约 1.5 核、内存峰值 82 MiB（`make dev-real-*` 只读实测）。

采集引擎内部：`engine.go` 负责公开控制和并发安全的状态快照，`scheduler.go` 的私有 `runState` 由 `Run` 单独拥有，负责监听、对账、队列及完成处理；`batch.go` 负责单批解析与事务提交。并发数从活动任务表推导，避免重复计数。

搜索摘要在 SQLite 行扫描时立即生成；一页仅保留命中元数据和摘要，不累积整页正文。单条正文仍需读入内存；这不是单条文本内存硬上限。

CLI 通过 `app.OpenReadOnly` 装配 `service`，不获取写锁；SQLite 在只读打开时检查表结构版本，不匹配则提示由 App 重建。`doctor` 的 agent 探测通过独立的 `app.Detect`，即使没有库也能运行。`show` 复用 `export` 的输出类型转换并控制折叠，`export` 命令直接委托 `service.Export`。正文按条目页输出，元数据仍随轮次和用量条数增长；跨页不是事务快照。SQLite 自身的 WAL/SHM 协调文件可能因只读连接而变化，agent 文件仍严格只读；使用方式见 [dev.md](dev.md)。

## Provider 模块划分

原则：机制相同且能用契约测试固定的，放公共模块；语义解释（轮次如何划分、用量如何计、输入如何分类）留在各自适配器。依赖单向：`model` ← `provider` ← 公共机制（`linefile`）← 各适配器 ← `provider/all` ← `app`；`capture` 依赖 `provider` 接口和自己定义的 `Scope` 接口（`projects.Manager` 实现；capture 只借用 `projects.Lease` 与错误值），`projects` 只依赖 `provider/model`；适配器之间不互相导入（`archtest` 检查）。

公共部分：`provider`（接口）、`linefile`（文件续读与 cursor 外壳）、`providertest`（契约）、`all`（登记），职责见上方包表。刻意不共享：

- 轮次状态机：Codex 有显式轮次 ID，Claude Code 靠父链与输入身份推断，合并只会增加分支开关。
- 指针、时间解析等几行的小函数：至少三个适配器以相同行为使用时再抽取。

适配器内部约定（Codex、Claude Code 已按此划分）：

| 文件 | 负责 |
|---|---|
| `<agent>.go` | 发现、监听根目录、路径到会话身份的唯一解释（`SourceFor` 与 `Discover` 共用）、版本探测（读数据，不调用程序） |
| `parse.go` | 把 `linefile` 交出的行送入状态机，收尾批次 |
| `cursor.go` | cursor 内容（内嵌 `linefile.Position`）与解码校验 |
| `record.go` | 原始格式解码；未知类型不透明忽略（Codex 的记录类型较少，放在 `parse.go`） |
| 状态文件 | 该 agent 独有的语义 |
| `testdata/` 与测试 | 脱敏样例、golden、手写语义断言 |

Codex 状态文件：`state.go` 按轮次 ID 路由事件，`turn.go` 负责轮次内条目与工具关联，`usage.go` 负责两种用量流；结束事件、模型和用量与条目使用同一套轮次身份。zstd 解码作为 `linefile.Decoder` 传入。

Claude Code 状态文件：`record.go` 另负责公共记录头与正文分类；`state.go` 的入口先统一继承父链上下文，再解释载荷，使忽略正文不丢失父链；`input.go` 负责普通/排队输入归一化、原生身份去重和建轮次，`state.go` 分开维护响应存储归属与父链输入上下文并产生用量，`blocks.go` 负责块身份及工具关联。版本探测每个文件只读前 64 行；每个批次只带每个会话和轮次的最终状态。

### 数据库型 provider（计划，OpenCode 实现前确定）

OpenCode 的数据是 SQLite 库。即使以只读模式打开，WAL 模式下读者也会写 `-shm` 中的读标记，这违反“agent 数据只读”；且 `archtest` 禁止 provider 导入 `database/sql`。计划：

- 新增 `internal/provider/sqliteread`，是唯一允许导入 SQLite 驱动的 provider 包，在 `archtest` 中作为显式登记的例外；其他 provider 包仍禁止。
- 先用 `os.Open` 把库文件及 `-wal` 复制为本项目数据目录下的快照，再打开快照读取；agent 文件只被读取，`providertest` 的只读冻结检查照常适用。两个文件不是原子复制，agent 可能在中途检查点：复制前后比较两者的大小与修改时间，不一致则重试，快照打不开按暂时不可读处理。
- cursor 记录行级水位（如 `time_updated`、行版本），不用字节偏移；契约另写 `providertest.RunDB`，覆盖原地更新、删除、快照落后于 WAL。

## 扩展

- **新增 agent**：实现 `provider.Provider`，包内按上文“Provider 模块划分”的约定分文件，按 `AGENTS.md` 的 provider 规则测试（文件型通过 `providertest.RunFile`）；在 `provider/all` 登记；在 `archtest` 的 `provider/all` 规则中加入。
- **新增界面功能**：在 `service` 加方法；桌面用的在 `Desktop` 上加，并给出 camelCase 传输类型，命令行继续用 `Sessions` 与 `export` 类型。
- **改表结构**：在 `store/sqlite` 升版本；派生数据重建，不做原地迁移。

## Desktop 前端

前端模块与数据所有权见 [desktop-ui.md 第 12 节](desktop-ui.md#12-前端模块与数据所有权)。历史核心持有唯一的条目与工具元数据；React hook 只观察不可变快照并拥有组件生命周期；时间线是纯转换，不做 I/O。未实现的页面不建空壳或伪服务。

`make frontend` 从锁文件安装依赖，依次执行 typecheck、公开入口行为测试、组件静态安全展示测试和干净重建；`make all` 与 `make app` 都先生成前端。`frontend/dist` 不跟踪。前端依赖的许可证只允许 MIT、Apache-2.0、ISC、BSD-3-Clause（因此不用 Vite 8 的 MPL-2.0 必需依赖和带 CC-BY 数据包的构建插件）；provider 图标为打包的官方 SVG，来源见 `THIRD_PARTY_NOTICES.md`。
