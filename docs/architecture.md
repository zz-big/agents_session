# 架构

包职责、不变量、进程入口与依赖。接口以代码为准，导入规则以 `internal/archtest` 为准；读取侧见 [read.md](read.md)。

```
agent 文件 ─► provider ─► capture ─► store/sqlite ◄─ service ◄─ cmd/asx-app、cmd/asx、remote
app：组合根，唯一认识具体实现
```

## 不变量

| 规则 | 检查 |
|---|---|
| 只有 `app` 认识具体实现 | `TestLayering` |
| 只有 `assemble` 构造模型行 | `TestProvidersBuildModelRowsOnlyThroughTheRecorder` |
| 前端只调用 `service.Desktop` | `TestFrontendLayering` |
| 只有 `capture` 写库、推导 `RepoID` | — |
| `model.Cursor` 只有产生它的 provider 能解读 | — |

## 包

包路径省略 `internal/`。契约列只写定义行为的文档或测试套件。

| 包 | 负责 | 契约 |
|---|---|---|
| `model` | 数据模型与采集规范，不依赖项目内包 | [store.md](store.md) |
| `pathutil` | 会话和项目路径的跨平台词法处理、SQLite 文件 URI | [capture.md](capture.md)、[store.md](store.md) |
| `store`、`store/sqlite` | 存储接口与 SQLite 实现（拥有表结构） | `storetest.Run` |
| `textindex`、`repoid` | 搜索分词与匹配；仓库地址规范化 | |
| `provider` | 适配器接口 | [provider.md](provider.md) |
| `provider/<agent>` | 路径规则、解码、调用记录器 | `providertest.Suite` |
| `provider/assemble` | 记录器，唯一产出模型行 | |
| `provider/linefile`、`filesource` | 文件续读、cursor 外壳、记录目录；路径布局与附件副本 | |
| `provider/dbsource` | 以只读方式打开库快照 | |
| `provider/all` | 注册表与 panic 保护 | |
| `snapshot` | 把原地修改的库复制成一致快照；每个进程用目录 flock（macOS、Linux）或 Windows 锁文件保护自己的 `owned-` 目录，首次复制时删掉没有进程锁住的（异常退出留下的） | |
| `fswatch` | 目录监听，macOS、Windows 与 Linux 各有原生实现 | |
| `capture` | 采集调度与写入 | [capture.md](capture.md) |
| `projects` | 项目选择、归属目录、范围栅栏 | |
| `service` | App 与 CLI 的唯一数据入口（[read.md](read.md#门面)） | [read.md](read.md)、`Desktop` 返回值样例 |
| `readview` | `asx read` 的选择、预算与展示（[client.md](client.md#asx-read)） | |
| `redact` | 凭据脱敏 | [privacy.md](privacy.md) |
| `readmodel` | 可移植的读取视图：会话、轮次、条目、附件与按页遍历；读取方只需 `readmodel.Source`（`GetSession`、`ListItems`）（[read.md](read.md#输出格式)） | |
| `export` | 把读取视图写成 Markdown / JSON | |
| `remote`、`remote/tailnet` | 远程只读查询、内嵌 Tailscale 节点（[remote.md](remote.md)） | `storetest.Run` |
| `atomicfile` | asx 自己文件的原子替换：同目录临时文件、落盘、改名，失败不留临时文件 | |
| `install` | 安装与移除 skill、命令链接（[client.md](client.md#安装)） | |
| `app` | 组合根、数据目录写锁、快照目录、卸载时删除数据 | 集成测试 |
| `config` | 路径与默认值 | — |
| `cmd/asx-app`、`frontend` | 桌面应用 | [desktop-ui.md](desktop-ui.md) |
| `cmd/asx` | 命令行 | 命令 golden、`make stack-test` |
| `cmd/asx-census` | 开发用记录类型统计（[dev.md](dev.md#命令)） | |

测试专用：`storetest`、`providertest`、`testkit`（[dev.md](dev.md#测试工具)）、`archtest`（[dev.md](dev.md#代码规则检查)）。

### provider 包内文件

| 文件 | 负责 | 必有声明 |
|---|---|---|
| `<agent>.go` | `Info`、`New`（路径与 `Sources`） | `func New`、`Info` |
| `coverage.go` | 采集覆盖 | `var coverage` |
| `cursor.go` | cursor 状态（内嵌 `linefile.Recording`） | `type checkpoint` |
| `parse.go` | `linefile.Machine` 的其余方法 | 返回 `*checkpoint` 的 `Start` |
| `record.go` | 原始记录类型、`Decode`、记录目录 | `var Catalog` |

- 必有声明由 `TestProviderPackagesRunTheSuiteAndPlaceDeclarations` 检查。
- 轮次划分不共享：各 agent 的边界信号不同，合并只会增加开关。

## 进程

| 入口 | 用途 | 写锁 |
|---|---|---|
| `app.New` | 桌面应用 | 要 |
| `app.OpenCapture` | `asx capture`、`asx projects add/remove` | 要，与 App 互斥（`app.ErrInUse`） |
| `app.OpenReadOnly` | 查询命令拿本机 `store.ReadOnly`；表结构版本不符时提示重建 | 不要 |
| `app.Health` | 把核实版本与版本比较交给 `service.Health`：按 agent 汇总诊断与版本，给 `asx status`（读 `app.OpenReadOnly` 打开的库）与桌面设置页 | 不要 |
| `app.OpenProjects`、`app.Detect` | `asx projects`、`asx status` | 不要，不打开库 |

- 名字只有一个来源：`config.Name`，正式版是 `asx`，用 `make CHANNEL=dev` 编译的是 `asx-dev`。数据目录 `~/.<名字>`、`~/.local/bin` 的命令、skill、窗口标题、CLI 提示与 Tailscale 节点名都由它得出；菜单栏图标旁显示渠道名。渠道写进二进制而不用环境变量：agent 经链接启动命令时带不上变量，会读到正式库。
- 数据目录里的文件名、环境变量名与包名不分渠道。
- `ASX_DATA_DIR`（默认 `~/.<名字>`）与 `ASX_AGENT_HOME` 重定位一切，给测试与临时目录用。
- CLI 不通知运行中的 App：需要进程间通道，与不开端口冲突。
- 监听用原生目录事件，队列满时丢路径并标记溢出，由对账补回。Windows 用目录变更通知与可取消的重叠 I/O，同时等待变更和取消事件，空闲时无定时轮询。Linux 用 inotify：逐个目录加监听，新建目录时补加并报告其中已有的文件；inotify 按 inode 监听，根目录被删除、移走，或运行中补加监听失败时，那棵树已无法完整监听，所以结束这次监听并关闭事件通道，由调度器对账后重新监听；监听数超出 `fs.inotify.max_user_watches` 时重新监听会报错并停止采集，不静默降级为轮询，修复办法是调高该上限。补加监听时持有描述符引用，取消时关闭描述符结束阻塞读取，空闲时同样无轮询。
- 除数据目录外，只写用户在系统对话框选定、不在 agent 数据目录内的附件另存路径（`Desktop.SaveAttachment`）。
- `service` 门面：`Projects`、`Capture` 与 `Place`（[read.md](read.md#门面)）给 CLI，采集引擎直接给菜单栏（暂停与恢复），`Desktop` 给 WebView；`Machines`（本机与名单里的电脑的 Reader、名单、探测、添加、移除）由 CLI 与 `Desktop` 共用，CLI 只把问题类型翻成提示。

## 依赖

版本见 `go.mod`、`frontend/package-lock.json`。

| 依赖 | 理由 |
|---|---|
| github.com/wailsapp/wails/v3 | 桌面应用与菜单栏，Go 原生 |
| golang.org/x/sys | Windows 文件锁、目录监听及卷状态，Linux inotify 等原生系统调用，BSD-3-Clause |
| modernc.org/sqlite | 纯 Go、免 cgo、含 FTS5 |
| github.com/klauspost/compress/zstd | 流式读压缩会话，BSD-3-Clause |
| tailscale.com（tsnet） | [远程查询](remote.md)的加密通道，BSD-3-Clause；只在开启时运行，使 `asx` 约 35 MB；版本受本项目 Go 版本限制 |
| react / react-dom | 界面组件，MIT |
| react-markdown、remark-gfm、rehype-highlight | Markdown 与代码高亮，MIT；不解析原始 HTML |
| typescript、@types/react、@types/react-dom | 类型检查，Apache-2.0 / MIT |
| vite | 构建，MIT；内置 TSX 转换 |
