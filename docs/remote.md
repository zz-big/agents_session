# 远程查询

在被查询端执行查询、只传回结果，不同步数据；通道是 Tailscale（端到端加密），是 asx 唯一的联网。协议见 [read.md](read.md#远程线上协议)，命令用法见 [client.md](client.md#查询别的机器)。

## 被查询的机器

| 开启方式 | 说明 |
|---|---|
| App 设置“远程访问” | 关闭即停止 |
| `asx remote serve` | 无 App 的机器用；前台运行，同时按已选项目采集，所以要写锁，App 或 `capture --watch` 运行时拒绝 |

- 两者共用 DataDir 的节点状态与名单；进程运行、机器未睡眠时可查。
- 只提供读方法；连接走进程内用户态网络栈，不占系统端口。

**节点**
- 内嵌 tsnet 节点 `asx-<本机名>`。首次登录：App 显示按钮，`serve` 打印链接；可设 `TS_AUTHKEY` 免交互。
- 用带 tag 的密钥登录时本机属于 tag，没有“我的设备”，每台来访设备都要允许。
- 关闭 tsnet 日志上传；协调与中继服务器仍可见元数据。

**文件**（DataDir）

| 文件 | 内容 | 写入方 |
|---|---|---|
| `tailscale/` | 节点状态 | 节点；退出登录时删除 |
| `remote-host.json` | 开关与设备名单 | 开关、允许、阻止、来访 |
| `remote-target.json` | 查询方默认目标 | `asx remote use/off` |
| `machines.json` | App 可切换查看的其他电脑 | 设置“其他电脑” |

- `serve` 记开关为开，之后 App 启动也自动开启；`serve off` 记为关，App 或 `serve` 运行时拒绝（它们持锁，只改文件会与节点不一致）。
- `asx remote`、`asx status` 显示开关；`status` 不创建文件。
- 上次开关或退出登录未完成时拒绝新操作；出错后再开启会重启节点。
- 退出登录注销节点并删除 `tailscale/`；节点未运行时临时启动来注销，失败则保留并提示到 Tailscale 后台删除，否则节点继续有效。

## 授权与设备名单

按 Tailscale 给出的调用方身份授权；来过的设备都记入名单（名字、账号、最近访问）。

| 状态 | 条件 | 放行 |
|---|---|---|
| 我的设备 | 与本机同一 Tailscale 用户 ID | 是 |
| 已允许 | 用户允许过 | 是 |
| 待允许 | 其他账号首次来访 | 否 |
| 已阻止 | 用户阻止过，优先 | 否 |

- 每次请求实时查本机账号，换账号后旧设备立即失效；带 tag 的设备不算“我的设备”；查不到账号时拒绝且不记名单。
- 操作只有允许与阻止：`asx remote devices`、`allow <id>`、`block <id>`，App 同名；只能操作来过的设备（来访后才知道 ID）。
- 名单在 `remote-host.json.lock` 下读改写，跨进程立即生效；文件损坏报错，不当空名单。
- 最近访问每设备一分钟最多写一次，首次立即写；不记次数（一条命令多个请求）。

## App 设置

“远程访问”分两部分：让别的电脑查看本机，与本机查看的其他电脑。

**让别的电脑查看本机**
- 入口：`Desktop.RemoteAccess`、`SetRemoteAccess`、`AllowDevice`、`BlockDevice`、`ForgetRemoteAccess`；关闭时名单仍可管理。
- `Links.OpenRemoteLogin` 只用系统浏览器打开节点正在等待的 https 登录链接，前端不能传网址。
- 设置页开着时每 3 秒刷新；开启 20 秒仍未连上也无登录链接时 `stalled` 为真。

**其他电脑**
- 入口：`Desktop.Machines`、`AddMachine`、`RemoveMachine`、`ProbeMachine`、`DiscoverMachines`；名单在 `machines.json`。
- 添加前先查询一次，连不上不加；名字按节点名校验。
- 本机节点运行时列出同一 tailnet 里名为 `asx` 或 `asx-*`、还没加过的设备，一键添加；节点未运行时只能手填。
- 切换与只读行为见 [desktop-ui.md](desktop-ui.md#21-布局)。
- App 查询也走系统 Tailscale，不走内嵌节点：内嵌节点只在开启远程访问时运行。要不装系统 Tailscale 也能查，需在查询时启动内嵌节点并经它拨号。

## 网络

- 出站按系统路由，不绑定物理网卡：绑定会绕过代理软件的 TUN，使 DNS 返回的假 IP（如 `198.18.x.x`）不可达。
- 只有系统 HTTP 代理、没有 TUN 时，tsnet 只认环境变量代理，从访达启动的 App 读不到，需能直连协调服务器。
- `tshttpproxy` 每次代理连接往标准 `log` 打一行且不可替换，故启动前滤掉这两类行。

## 查询的一方

- 经系统 Tailscale（同一账号）访问 `http://<节点名>`，不内嵌节点（每条命令要多几秒）。Linux 也可用。
- 10 秒连不上即放弃：对方离线时 Tailscale 不回应。按原因提示：

| 现象 | 常见原因 | 提示 |
|---|---|---|
| 解析不了或回复非 asx | 没装或没登录 Tailscale，DNS 或代理拦截 | `tailscale up` |
| 无回应 | 对方睡眠或没开远程访问 | 检查对方 |
| 连接被拒绝 | 对方在线但没开 | 在对方开启 |
