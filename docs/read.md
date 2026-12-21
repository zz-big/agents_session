# 读取链路

库经 `store.Reader` 读出，各端换成自己的格式。签名以 `internal/store/store.go`、`internal/service` 为准；分页、筛选、搜索语义见 [store.md](store.md#读写)。

## 门面

| 门面 | 调用方 | 做什么 |
|---|---|---|
| `store.Reader`、`service.Place` | CLI 的查询命令 | 每条命令只拿一个 Reader：本机库，或 `--machine` 那台的 `remote.Client`；`Place` 把引用解析成会话键，同一命令的 `latest~N` 共用一次列表（[client.md](client.md#查询别的机器)） |
| `service.Desktop` | WebView | 换成 camelCase 传输类型；项目会话、轮次目录、附件 |
| `remote.Handler` | 另一台机器的 `remote.Client` | 读方法原样暴露为 HTTP，无写入、采集、设置入口 |

`remote.Client` 也实现 `store.Reader`：查远程只换 Reader，脱敏与格式化在查询方完成，所以输出与本地相同。

## 输出格式

| 端 | 定义 | 脱敏 | 时间 |
|---|---|---|---|
| CLI 文本 / `--json` | `cmd/asx`，字段名来自 `readmodel` | `search` 摘要 | 文本本地时区，JSON UTC |
| `asx export` | `internal/export`（`readmodel` 写成 Markdown / JSON） | 否 | UTC |
| `asx read` | `internal/readview`（复用 `readmodel.Walk`） | 默认，`--raw` 关闭 | UTC |
| 桌面 | `service.Desktop` 传输类型 | 否 | UTC，前端格式化 |
| 远程线上 | `store` 类型的 JSON | 由查询方 | UTC |

`model`、`store` 只是存储契约，不直接给前端；可移植 JSON 字段名属于 `readmodel`。

## 分页与一致性

- 会话、条目、搜索按游标分页；跨页不是事务快照，采集中读到各页提交时的数据。需要静态导出时先暂停采集。
- `export` 与 `asx read` 先读元数据，再按条目页流式输出，正文内存为一页；`read` 的窗口见 [client.md](client.md#asx-read)。
- 桌面续读失败保留已有内容并重试原游标（[desktop-ui.md](desktop-ui.md#8-全局状态刷新与键盘)）。

## 桌面端接口

前端只调 `service.Desktop`（`TestFrontendLayering`）。缺口不是已批准接口，改共享接口先提案。

弹框、在访达显示、打开文件与网址、移到废纸篓、退出 App 经 `service.Shell`，由 `cmd/asx-app` 用窗口实现；没有窗口（`asx remote serve`、测试）时这些方法报 `ErrNoShell`（包着 `errors.ErrUnsupported`）。

读方法（项目、会话、详情、正文、轮次目录、搜索、附件、另存）第一个参数是电脑，一律经 `service.Machines` 取 Reader 与已选项目，本机与别的电脑走同一条路径：空串是本机（`service.Local`，项目取本机已选目录）；否则须在[电脑名单](remote.md#app-设置)里，经 `remote.Client` 读对方的库，项目取对方的已选目录，名单外报 `remote.ErrUnknownMachine`。没有服务端“当前电脑”，迟到的回复不会串到别的电脑。本机的已选项目每次直接读 `projects.Manager`；别的电脑的在 `Desktop.Projects` 时取回并记住，会话、详情、搜索用记住的那份（没有时才取），移除电脑时丢弃。别的电脑改了选择，要等下一次 `Desktop.Projects` 才看到。别的电脑的附件 `Openable` 恒为假。

| 需求 | 入口 | 行为与缺口 |
|---|---|---|
| 项目与会话 | `Desktop.Projects`、`SelectProjects`、`Sessions` | 只返回已选目录；按一个项目分页，只含主会话；`SelectProjects` 返回不表示补采完成 |
| 选文件夹 | `Desktop.ChooseFolder` | 取消返回空串 |
| 详情 | `Desktop.Session` | 概要、轮次、模型、token |
| 正文 | `Desktop.Items` | 按 Kinds、轮次范围、双向游标；工具调用与附件挂在所属条目上；无按条目直取 |
| 轮次目录 | `Desktop.Outline` | 全部轮次及首条用户输入前 80 字符，正文不出服务 |
| agent 名 | `Desktop.Agents` | provider `Info` |
| 附件 | `Desktop.Attachment` | base64，一次读入（≤ 5 MiB） |
| 另存附件 | `Desktop.SaveAttachment` | 路径由弹框取得，前端不能指定；落在 agent 数据目录内拒绝 |
| 引用型附件 | `Desktop.RevealAttachment`、`OpenAttachment` | 路径不可信：解析链接后只打开 `Attachment.Openable` 白名单内的普通文件，其余只在访达显示 |
| 搜索 | `Desktop.Search` | 文本与分页；无筛选、命中偏移、按会话筛选 |
| 采集状态 | `Control.Status/Pause/Resume/ReconcileNow` | 只供菜单栏；`Control.Changes` 返回通道，不注册给 Wails |
| 关于 | `Desktop.About`、`OpenLatestRelease`、`OpenRepository`、`OpenIssues` | 名字、版本、系统与本平台安装命令；链接由后端固定，前端不能传地址；用浏览器打开，App 自己不联网 |
| 卸载 | `Desktop.Uninstall` | 见 [client.md](client.md#卸载) |
| 远程访问与其他电脑 | `Desktop.RemoteAccess`、`Desktop.Machines` 等 | 见 [remote.md](remote.md#app-设置) |

## 远程线上协议

`store.Reader` 的方法加 `Projects`（被查询方的已选项目目录）即线上契约；来源状态、来源错误与诊断不经网络。

- 请求：`POST /v1/store/<方法名>`，体为参数 JSON；超 1 MiB 回 413，无法解析 400，未放行 403。
- `Stats` 另带查询方时区名（`TZ`，否则 `/etc/localtime`，再否则 UTC），由被查询方分天。
- 回复：200 加 `{result}` 或 `{error, kind}`，客户端按 `kind` 还原为可 `errors.Is` 的错误：

| kind | 错误 |
|---|---|
| `not_found` | `store.ErrNotFound` |
| `invalid_cursor` | `store.ErrInvalidCursor` |
| `unsupported` | `errors.ErrUnsupported` |
| `canceled`、`deadline` | `context.Canceled`、`context.DeadlineExceeded` |
| `forbidden` | `remote.ErrForbidden` |

- 无 asx 错误的非 200 或非 asx JSON报 `remote.ErrUnreachable`。
