# 仓库架构

接口与类型以代码为准，依赖规则以 `internal/archtest` 为准。本文说明每个包负责什么、契约在哪、进程怎么装配。

## 包

| 包 | 负责 | 不做 | 契约 |
|---|---|---|---|
| `internal/model` | 统一数据模型，各层共享的唯一类型来源 | 不依赖任何项目内包 | [store.md](store.md#建模规则) |
| `internal/provider` | 适配器接口：来源单元与模式、清单、事件路由、归属、解析 | — | [provider.md](provider.md#接口语义)；文件型跑 `providertest.Suite` |
| `internal/provider/<agent>` | 发现来源，把一个单元解析为 `model.Batch` | 不写库、不监听、不写任何文件 | 同上 + golden；数据库型见 [provider.md](provider.md#opencode) |
| `internal/provider/linefile` | 文件型续读：cursor 外壳、`Parse` 与 `Identify` 驱动、有界前缀读取、记录目录 | 不解释行内容、不定义 cursor 内容 | `read_test.go`、`parse_test.go` + 各 provider 的 `Suite` |
| `internal/provider/filesource` | 文件型路径布局：安装检测、清单、事件路由、单元状态；按路径读取 agent 保存的附件副本（`ReadAttachment`，见 [provider.md](provider.md#附件)） | 不打开会话文件内容 | `filesource_test.go`、`attachment_test.go` |
| `internal/provider/assemble` | 组装模型行的共用规则：时间、条目、工具配对、会话时间线；附件的种类与媒体类型、引用型附件、按条目编号与诊断（`Attacher`） | 不决定轮次划分与条目种类，不读文件 | `assemble_test.go`、`timeline_test.go`、`attachments_test.go` + 各 provider 的 golden |
| `internal/provider/all` | 已启用的 provider 清单（依赖经 `all.Deps` 注入）；panic 保护层；记录类型统计 `Census` | — | `guard_test.go`、`census_test.go` |
| `internal/snapshot` | 把会被原地修改的数据库文件（库与 `-wal`）复制成一致的快照 | 不打开数据库、不认识任何 agent | `snapshot_test.go` |
| `internal/fswatch` | 报告目录变更，事件丢失时报 Overflow；只有 macOS（FSEvents，需要 cgo）实现，其他平台 `Watch` 返回 `ErrUnsupported`，所以 Linux 上的 `asx` 只用来查询远程 Mac | 不解析、不过滤 agent | 实现自测 |
| `internal/store` | 存储接口 | — | [store.md](store.md)；`storetest.Run` |
| `internal/store/sqlite` | SQLite 实现，拥有表结构及其版本 | 不调用 provider | 同上 |
| `internal/projects` | 会话归属目录、已选文件夹的覆盖判断、项目设置、提交时的范围栅栏 | 不解析正文、不操作 store | `projects_test.go`、app 集成测试 |
| `internal/capture` | 采集调度：对账、去抖、按模式写入、重置、重试、并发、暂停、状态；写入前校验批次 | 不认识 agent 格式、不读路径配置 | [capture.md](capture.md)；`testkit` 与 `scope_test.go` |
| `internal/readview` | `asx read` 的选择、整轮预算窗口、脱敏与展示 | 不解析命令引用、不打开数据库或 agent 文件 | 包内测试 |
| `internal/redact` | 高置信度凭据的匹配与替换位置 | 不访问文件或网络、不截断 | 每条规则的正反例与重叠测试 |
| `internal/export` | Markdown / JSON 流式导出与可移植输出类型 | 不读 agent 文件、不拥有 writer | 包内测试 |
| `internal/service` | App 与命令行的唯一数据入口，见下文“服务入口” | 不装配实现 | `desktop_test.go` 固定桌面传输字段 |
| `internal/app` | 组合根：唯一认识具体实现的地方；数据目录写锁；快照目录的创建与关闭 | 不含业务逻辑 | 集成测试 |
| `internal/install` | 安装与移除 asx 的 skill 和命令链接，判断每个技能目录的状态，见 [client.md](client.md#安装) | 不写声明目录下 `asx` 以外的任何位置，不改动不是 asx 写的项 | `install_test.go`（临时 home） |
| `skills` | 内嵌 `skills/asx/SKILL.md`，供安装使用 | — | — |
| `internal/config` | 路径与默认值 | — | — |
| `internal/repoid` | 仓库地址 → 规范化标识 | 不解析 SSH 别名 | 包内测试 |
| `internal/remote` | 远程查询：把 `store.Reader` 包装成 HTTP+JSON 的服务端与客户端、按调用方身份授权、默认远程目标，见 [client.md](client.md#远程查询) | 不写库；不含 Tailscale | `storetest.Run` 跑通远程客户端 + 授权测试 |
| `internal/remote/tailnet` | 内嵌的 Tailscale 节点：登录、状态、监听与身份查询 | 由 `internal/app/tailnethost` 包成 `app.NewRemoteHost`，`cmd/asx-app` 与 `asx remote serve` 把它传给 `app.New`；`app` 不导入它，入口也不直接导入它。生产代码没有“无远程”的实现，测试在测试文件里各自提供 | 节点名、卡住判断测试 |
| `internal/textindex` | 搜索唯一的分词与匹配语义 | 不依赖数据库 | 包内测试 + `storetest` 搜索用例 |
| `cmd/asx-app` | 桌面应用入口（Wails）；系统对话框 `Folders`（选项目文件夹）、`Files`（附件另存为）、`Links`（用浏览器打开远程访问的登录链接）；启动时确保 `asx` 命令链接；窗口大小 | 除窗口大小外不自己写文件 | `window_test.go` |
| `cmd/asx` | 命令行：参数校验、调度、文本与 JSON 展示，见 [client.md](client.md) | 不调用具体 store / provider / capture | 命令 golden、集成测试、`make stack-test` |
| `cmd/asx-census` | 开发命令：输出 `app.Census` 的 JSON，见 [dev.md](dev.md#命令) | 不打开数据库、不写文件 | `census_test.go`（`provider/all`） |
| `frontend` | 桌面 WebView 前端与内嵌产物，见 [frontend.md](frontend.md) | — | — |

只能被测试导入的支撑包：

| 包 | 用途 |
|---|---|
| `internal/store/storetest` | 存储契约套件 |
| `internal/provider/providertest` | 文件型适配器契约套件（`Suite`）、golden 与样例工具 |
| `internal/testkit` | 假 provider、假 watcher、可卡住 Apply 的 store 包装、临时 SQLite 库、`Gate`；用法见 [dev.md](dev.md#测试工具) |
| `internal/archtest` | 代码规则检查，理由见 [dev.md](dev.md#代码规则检查) |

## 关键不变量

- 只有 `app` 认识具体实现；其他包只依赖接口。
- 只有 `capture` 调用 `store.Writer`。`RepoID` 只由 capture 推导，provider 只记录原始 `Repo`。
- 桌面 WebView 只调用 `service.Desktop`；前端不读 `model`、`store` 的 Go 字段名。
- `model.Cursor` 只有产生它的 provider 能解读。
- 依赖单向：`model` ← `provider` ← 公共机制 ← 各适配器 ← `provider/all` ← `app`。适配器之间不互相导入；`capture` 只依赖 `provider` 接口和自己定义的 `Scope` 接口，`projects` 只依赖 `provider` 与 `model`。

## 进程与生命周期

**组合根**
- `app.New` 获取数据目录的写锁（flock，进程退出或崩溃时由系统释放）。同一目录上的第二个写入进程立即失败（`app.ErrInUse`），不交错写入。
- `Stop` 等待在途写入，再关闭数据库。`Core` 只用一次，重启就是新的 `Core`。
- 采集运行错误记在 `capture.Status.Err`（状态为 error 时），`asx capture` 原样返回；App 里只打印到 stderr，尚未接入日志与诊断页。

**入口**

| 入口 | 用途 | 写锁 | 打开派生库 |
|---|---|---|---|
| `app.New` | 桌面应用 | 要 | 读写 |
| `app.OpenCapture` | `asx projects add/remove`、`asx capture` | 要（与 App 互斥） | 读写；与 App 共用组装，但不链接自带命令 |
| `app.OpenReadOnly` | 查询命令（`list`、`search`、`read`、`stats`、`export`） | 不要 | 只读，检查表结构版本，不匹配时提示由 App 或 `asx capture` 重建 |
| `app.OpenProjects` | `asx projects`（不带子命令） | 不要 | 不打开；只读设置并刷新归属 |
| `app.Detect` | `asx status` 的 agent 探测 | 不要 | 不打开；单个 agent 失败只留在它那一行，只有取消是全局错误 |

- 只读入口从不启动采集。跨页读取不是事务快照；SQLite 只读连接可能改动派生库自己的 `-wal/-shm`，agent 文件始终只读。
- `asx capture` 经 `service.Capture.UntilIdle` 启动引擎，按变化通知（[capture.md](capture.md#状态与变化通知)）等到首次对账后空闲；`--watch` 等待中断信号，再由 `Core.Stop` 收尾。
- CLI 不通知正在运行的 App：那需要进程间通道，与不开端口的约束冲突。
- 刷新 OpenCode 归属会在 `<DataDir>/snapshots` 下建本进程的库快照，入口返回的关闭函数删除它。

**路径**
- `ASX_AGENT_HOME`（发现 agent 数据，默认用户主目录）与 `ASX_DATA_DIR`（数据库与项目设置，默认 `~/.asx`）重定位 App 读写的一切；相对路径转为绝对路径。
- 生产不设置。开发环境由 Makefile 只把 `ASX_DATA_DIR` 设为 `~/.asx-dev`，与生产读同一份 agent 数据，从不碰生产库。

**文件监听**
- FSEvents，原生延迟 200ms。原生串行队列负责全部发送；取消时先排空队列再关闭输出，回调不会与关闭竞争。
- 队列饱和时丢一条路径、换一个溢出标记，生产者从不等待消费者，丢失的路径由对账补回。sink 运行在串行回调队列上，不能同步调用 `Close`。

**服务入口（`internal/service`）**

| 门面 | 调用方 | 内容 |
|---|---|---|
| `Sessions` | CLI | 只读查询与 `asx read` 的预算窗口（`readview`）；只需要 `store.Reader`，不依赖 App |
| `Projects` | CLI | 只读刷新归属并读取已选范围 |
| `Capture` | CLI | 修改项目范围，采集到空闲 |
| `Control` | App 菜单栏 | 采集控制；只在 App 进程可用，不注册给 Wails |
| `Desktop` | 桌面 WebView | 唯一的前端门面；传输类型为 camelCase JSON，只含前端读取的字段；方法语义见 [desktop-ui.md](desktop-ui.md#9-依赖的后端接口) |

另存附件只写用户在系统对话框里选定、且不在任何 agent 数据目录内的路径；目录清单由 `app` 从各 provider 的 `Detect` 注入。

## 依赖

Go 版本以 `go.mod` 为准；前端精确版本与解析结果以 `frontend/package.json` / `frontend/package-lock.json` 为准。

| 依赖 | 为什么 |
|---|---|
| github.com/wailsapp/wails/v3 | 桌面应用与菜单栏，Go 原生 |
| modernc.org/sqlite | 纯 Go，免 cgo，含 FTS5；也用于只读打开 OpenCode 库的快照 |
| github.com/klauspost/compress/zstd | 流式读取 Codex 与 DeepSeek Harness 的压缩会话，BSD-3-Clause |
| tailscale.com（tsnet） | 远程查询的设备间加密通道，BSD-3-Clause；App 与 `asx remote serve` 内嵌它（`asx` 因此约 35 MB），只在开启远程访问时运行，日志上传关闭。版本受本项目 Go 版本限制：更新的版本要求更新的 Go |
| react / react-dom | 桌面组件与渲染，MIT |
| react-markdown | 历史消息的 Markdown 渲染，MIT；组件可逐个覆盖（链接、图片、代码头、表格），关闭原始 HTML |
| remark-gfm / rehype-highlight | 表格、列表扩展与本地代码高亮，MIT；不解析原始 HTML，不执行代码 |
| typescript | 严格类型检查，Apache-2.0 |
| vite | 静态产物与测试组件构建，MIT；使用内置 TSX 转换，不需要 Babel/React 构建插件 |
| @types/react / @types/react-dom | 对应 React 类型，MIT |
| happy-dom | 交互组件测试的 DOM，MIT；只是开发依赖，不进产物；带入的 entities 为 BSD-2-Clause |

## 包内划分

### capture

- `engine.go`：公开控制和并发安全的状态快照。
- `scheduler.go`：私有 `runState` 由 `Run` 单独拥有，负责监听、对账、队列及完成处理。
- `batch.go`：单批解析与事务提交。
- 并发数从活动任务表推导，避免重复计数。

### provider

**放哪里**：机制相同、能用契约测试固定的放公共模块；语义解释（轮次如何划分、用量如何计、输入如何分类）留在各适配器。公共模块的职责见上方包表，语义见 [provider.md](provider.md#接口语义)。

**标准组合**：文件型 provider 嵌入 `filesource.Layout`，在 `Sources` 里为每种来源登记模式与 `linefile.NewSource(machine, options)`（整文件读取的用 `filesource.WholeFile`），`Layout` 据此统一实现 `Parse`、`Identify` 与记录目录；provider 自己只写路径规则、`Machine` 和记录目录。归属由 `Machine.Identity` 从同一个状态读出。需要特殊处理的方法由 provider 覆盖；不适合的 agent 直接实现 `provider.Provider`。

**刻意不共享**
- 轮次划分：Codex 有显式轮次 ID，Claude Code 靠父链与输入身份推断，合并只会增加分支开关，两者共用轮次表（`assemble.Turns`）与轮次内的组装（`assemble.Turn`），各自决定何时开新轮次、晚到记录归哪个轮次。DeepSeek、Kimi、Grok Build 按开始与结束记录顺序划分，共用 `assemble.Timeline`，何时开始、结束仍由各自决定。OpenCode 整读一个会话，不需要续读状态，不用它。
- 几行的小函数（指针、JSON 取值）：至少三个适配器以相同行为使用时再抽取。时间解析例外，它承载“库中统一存 UTC 毫秒”的规则，放在 `assemble`。

**适配器内的文件**

| 文件 | 负责 | 必有的声明 |
|---|---|---|
| `<agent>.go` | `Info`、`New`（`filesource.Layout` 的路径规则与 `Sources`）、路径解析、版本探测（读数据，不调用程序） | `func New`、`Info` |
| `coverage.go` | 采集覆盖声明 | `var coverage` |
| `cursor.go` | cursor 状态（内嵌 `linefile.Checkpoint`）与状态自洽检查 | `type checkpoint` |
| `parse.go` | 主 `linefile.Machine` 的全部方法：`Start`、`Resume`、`Line`、`Identity` | 返回 `*checkpoint` 的 `Start` |
| `record.go` | 原始格式解码、JSON 取值小工具与记录目录 | `var Catalog` |
| 其余文件 | 按语义命名，只放该 agent 独有的一块语义 | — |
| `testdata/` 与测试 | 脱敏样例、golden、手写语义断言 | `providertest.Suite` |

“必有的声明”一列由 `TestProviderPackagesRunTheSuiteAndPlaceDeclarations` 检查，数据库型 provider 只要求前两行。

- **Codex**：`state.go` 按轮次 ID 路由事件，`turn.go` 负责轮次内条目与工具关联，`usage.go` 负责两种用量流；结束事件、模型和用量与条目共用一套轮次身份。`index.go` 是标题索引的状态机 `sessionIndex`；压缩会话是单独的来源种类，只是解码方式不同。
- **Grok Build**：`migration.go` 合并新旧两个目录的 `Layout`，同一会话迁移后只采新位置；`workdir.go` 从工具路径反推工作目录；`meta.go` 读会话元数据。
- **Kimi**：`state.go` 读 `state.json` 并负责归属；`title.go` 负责标题运行，包括把标题运行的变化折进 `state.json` 单元的指纹与路由。
- **Claude Code**：`record.go` 另负责公共记录头与正文分类；`state.go` 先继承父链上下文再解释载荷，使被忽略的记录不丢父链，并分开维护响应的存储归属与父链输入上下文；`input.go` 负责普通与排队输入的归一化、原生身份去重和建轮次；`blocks.go` 负责块身份及工具关联。

## 扩展

- **新增 agent**：步骤见 [provider.md](provider.md#新增-agent)。
- **新增界面功能**：在 `service` 加方法；桌面用的加在 `Desktop` 上并给出 camelCase 传输类型，命令行继续用 `Sessions` 与 `export` 类型。
- **改表结构**：在 `store/sqlite` 升版本；派生数据重建，不做原地迁移。
