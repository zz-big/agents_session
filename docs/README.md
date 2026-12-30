# asx 文档

asx 是个人用的多 agent 会话采集工具：把本机各编程 agent（Codex、Claude Code、OpenCode、Grok Build、Kimi、DeepSeek Harness、Antigravity、Pi）的会话采进一个本地库，让人和 agent 都能跨 agent、跨电脑找到并接着用之前的会话。

## 解决什么

- 换了 agent，之前在别的 agent 里做的事没法接着做：任何 agent 都能用 `asx read` 读其他 agent 的旧会话（[client.md](client.md)）。
- 换了电脑，另一台上的会话看不到：在自己的设备之间经 Tailscale 远程查询（[remote.md](remote.md)）。
- 自己要找回、翻看历史：桌面应用阅读与搜索（[desktop-ui.md](desktop-ui.md)），CLI 列表、搜索、统计、导出。

## 约束

- **agent 数据只读**：不写 agent 文件、不装 hook、不运行 agent；唯一例外是安装 asx 自己的 skill 与命令（[client.md](client.md#安装)）。测试强制。
- **默认不联网**：无遥测、无更新检查、不开端口；唯一联网是用户开启的远程查询。测试强制。
- **库只存派生数据**：原文以 agent 文件为准，表结构变了就删库重建。
- **只靠文件监听 + 定时对账**，零打扰、低开销；支持 macOS 与 Windows（Go + Wails），Linux 只提供命令行。
- **出本机的读取默认脱敏**（[privacy.md](privacy.md)）。

## 已定决策

| 决策 | 理由 |
|---|---|
| 解析、采集、存储、分词自写，可参考 agentsview（MIT）的格式处理 | 其代码在 `internal/` 下不能导入；移植规则见 `AGENTS.md` |
| macOS 用 FSEvents（移植自 agentsview），Windows 用 ReadDirectoryChangesW，Linux 用 inotify | 每个目录树使用一个监听句柄，避免为大量会话文件逐个监听 |
| Linux 只发命令行 | Linux 多为服务器与开发机；桌面版要 GTK、WebKitGTK 与 cgo，托盘在各桌面环境表现不一，测试覆盖不到 |
| 远程查询只传结果、不同步数据，走 Tailscale | 不用自建服务器或公网地址，设备间端到端加密 |

## 索引

一类事实只在一处写，别处链接；只写已实现的当前事实，不写规划。

| 来源 | 唯一负责 |
|---|---|
| 本文 | 定位、约束、已定决策 |
| [desktop-ui.md](desktop-ui.md) | 桌面应用形态与菜单栏边界；页面、展示、交互 |
| [frontend.md](frontend.md) | 前端工程：模块与数据所有权、外部边界、构建 |
| [architecture.md](architecture.md) | 包职责与契约位置、不变量、进程入口、provider 包内文件、依赖 |
| [store.md](store.md) | 采集规范、建模规则、存储接口语义（写入、分页、筛选、搜索、统计）、SQLite 实现 |
| [provider.md](provider.md) | provider 接口、记录器、文件续读、附件、质量保障、新增 agent |
| `agents/<agent>.md` | 每个 agent：来源与身份、解析要点、记录目录、采集覆盖与缺口 |
| [read.md](read.md) | 读取链路：门面、输出格式、分页一致性、桌面端接口、远程协议 |
| [capture.md](capture.md) | 采集：项目范围、何时解析、写入、调度、状态 |
| [client.md](client.md) | 命令行行为、`asx read`、查询别的机器、skill 与安装 |
| [remote.md](remote.md) | 远程查询：开启与节点、授权、网络、查询方连接 |
| [privacy.md](privacy.md) | 脱敏：为什么、匹配什么、边界与重叠 |
| [dev.md](dev.md) | 开发命令与隔离；测试工具与代码规则检查的理由 |
| `AGENTS.md` | 实现者规则：底线、代码、需先确认的变更、测试与文档 |
| `THIRD_PARTY_NOTICES.md` | 移植代码的来源与许可证 |
| 代码 | 签名与类型（`internal/model`、`provider`、`store`）、默认值（`config`）、表结构（`store/sqlite`） |
| 测试 | 行为契约（`storetest`、`providertest`）、分层与代码规则（`archtest`） |
