# 架构

接口以代码为准，依赖规则以 `internal/archtest` 为准。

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
| 只有 `capture` 写库；`RepoID` 只由 capture 推导 | — |
| `model.Cursor` 只有产生它的 provider 能解读 | — |

## 包

| 包 | 负责 | 契约 |
|---|---|---|
| `internal/model` | 数据模型与采集规范，不依赖项目内包 | [store.md](store.md) |
| `internal/store`、`store/sqlite` | 存储接口与 SQLite 实现（拥有表结构） | `storetest.Run` |
| `internal/textindex` | 搜索的分词与匹配语义 | 包内测试 |
| `internal/repoid` | 仓库地址 → 规范化标识 | 包内测试 |
| `internal/provider` | 适配器接口 | [provider.md](provider.md) |
| `internal/provider/<agent>` | 路径规则、解码、翻译成记录器调用 | `providertest.Suite` |
| `internal/provider/assemble` | 记录器，唯一产出模型行 | 包内测试 |
| `internal/provider/linefile` | 文件续读、cursor 外壳、记录目录 | 包内测试 |
| `internal/provider/filesource` | 文件型路径布局与附件副本读取 | 包内测试 |
| `internal/provider/all` | provider 注册表与 panic 保护层 | 包内测试 |
| `internal/snapshot` | 把会被原地修改的库复制成一致快照 | 包内测试 |
| `internal/fswatch` | 目录变更监听，只有 macOS 实现 | 实现自测 |
| `internal/capture` | 采集调度与写入 | [capture.md](capture.md) |
| `internal/projects` | 项目选择、归属目录、提交时的范围栅栏 | 包内测试 |
| `internal/service` | App 与 CLI 的唯一数据入口 | `desktop_test.go` |
| `internal/readview` | `asx read` 的选择、预算与展示 | 包内测试 |
| `internal/redact` | 凭据脱敏（[privacy.md](privacy.md)） | 包内测试 |
| `internal/export` | Markdown / JSON 导出 | 包内测试 |
| `internal/remote`、`remote/tailnet` | 远程只读查询与内嵌 Tailscale 节点（[client.md](client.md#远程查询)） | `storetest.Run` |
| `internal/install` | 安装 asx 的 skill 与命令链接（[client.md](client.md#安装)） | 包内测试 |
| `internal/app` | 组合根、数据目录写锁、快照目录 | 集成测试 |
| `internal/config` | 路径与默认值 | — |
| `cmd/asx-app`、`frontend` | 桌面应用（[desktop-ui.md](desktop-ui.md)、[frontend.md](frontend.md)） | 前端测试 |
| `cmd/asx` | 命令行（[client.md](client.md)） | 命令 golden、`make stack-test` |
| `cmd/asx-census` | 开发用记录类型统计（[dev.md](dev.md#命令)） | `census_test.go` |

测试专用：`storetest`、`providertest`、`testkit`（[dev.md](dev.md#测试工具)）、`archtest`（[dev.md](dev.md#代码规则检查)）。

### provider 包内文件

| 文件 | 负责 | 必有声明 |
|---|---|---|
| `<agent>.go` | `Info`、`New`（路径规则与 `Sources`）、版本探测 | `func New`、`Info` |
| `coverage.go` | 采集覆盖 | `var coverage` |
| `cursor.go` | cursor 状态（内嵌 `linefile.Recording`） | `type checkpoint` |
| `parse.go` | `linefile.Machine` 的四个方法 | 返回 `*checkpoint` 的 `Start` |
| `record.go` | 原始记录类型、解码、记录目录 | `var Catalog` |

`TestProviderPackagesRunTheSuiteAndPlaceDeclarations` 检查必有声明。轮次划分不共享：各 agent 的边界信号不同，合并只会增加开关。

## 进程

| 入口 | 用途 | 写锁 |
|---|---|---|
| `app.New` | 桌面应用 | 要 |
| `app.OpenCapture` | `asx capture`、`asx projects add/remove` | 要，与 App 互斥（`app.ErrInUse`） |
| `app.OpenReadOnly` | 查询命令，表结构版本不符时提示重建 | 不要 |
| `app.OpenProjects` | `asx projects` | 不要，不打开库 |
| `app.Detect` | `asx status` | 不要，不打开库 |

- `ASX_DATA_DIR`（默认 `~/.asx`）与 `ASX_AGENT_HOME` 重定位一切；开发时 Makefile 只把前者设为 `~/.asx-dev`。
- CLI 不通知运行中的 App：那需要进程间通道，与不开端口的约束冲突。
- 监听用 FSEvents，队列满时丢路径并标记溢出，由对账补回。
- 另存附件只写用户在系统对话框里选定、且不在任何 agent 数据目录内的路径。
- `service` 门面：`Sessions`、`Projects`、`Capture` 给 CLI，`Control` 给菜单栏，`Desktop` 给 WebView（camelCase 传输类型）。

## 依赖

Go 版本见 `go.mod`，前端版本见 `frontend/package-lock.json`。

| 依赖 | 理由 |
|---|---|
| github.com/wailsapp/wails/v3 | 桌面应用与菜单栏，Go 原生 |
| modernc.org/sqlite | 纯 Go、免 cgo、含 FTS5 |
| github.com/klauspost/compress/zstd | 流式读压缩会话，BSD-3-Clause |
| tailscale.com（tsnet） | 远程查询的加密通道，BSD-3-Clause；只在开启远程访问时运行，`asx` 因此约 35 MB；版本受本项目 Go 版本限制 |
| react / react-dom | 界面组件，MIT |
| react-markdown、remark-gfm、rehype-highlight | Markdown 与代码高亮，MIT；不解析原始 HTML |
| typescript、@types/react、@types/react-dom | 类型检查，Apache-2.0 / MIT |
| vite | 构建，MIT；内置 TSX 转换 |
| happy-dom | 组件测试 DOM，MIT；只用于开发 |
