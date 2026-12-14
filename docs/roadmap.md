# 路线图

阶段定义见 [overview.md](overview.md#阶段)。本文只记各阶段的当前状态、下一步与待定项；完成记录在 git 提交与 PR 中。

## 当前状态

| 阶段 | 已有 | 未做 |
|---|---|---|
| M0 采集 | Codex（含压缩会话）、Claude Code 增量采集；OpenCode 库快照整读（[provider.md](provider.md#opencode)）；Grok Build（原 Cursor）agent 对话记录增量采集（[provider.md](provider.md#grok-build)）；Kimi 桌面版内嵌 Kimi Code 的事件记录增量采集（[provider.md](provider.md#kimi)）；DeepSeek Harness 压缩会话日志增量采集（[provider.md](provider.md#deepseek-harness)）；FSEvents、去抖、对账、事务写入；先选项目再采集（[capture.md](capture.md#项目范围)） | OpenCode：引用型附件（`blob_ref`）、压缩、中断与工具耗时（[provider.md](provider.md#opencode) 的采集覆盖）；Grok Build：`meta.json` 的工作目录、旧版 IDE 库与 CLI 库（[provider.md](provider.md#grok-build)）；Kimi：子 agent、错误、压缩与独立 CLI（[provider.md](provider.md#kimi)）；DeepSeek Harness：子 agent、中断、压缩与 `DSH_HOME`（[provider.md](provider.md#deepseek-harness)） |
| M1 个人 | 存储层搜索、统计、导出、诊断；CLI `projects/capture/list/search/read/stats/export/status`（[client.md](client.md#命令行行为)）；桌面：阅读、搜索与附件（各页状态见 [desktop-ui.md §1](desktop-ui.md#1-目标与范围)） | 附件：Codex 中没有完成事件的工具（`exec`、`view_image` 等）及其输出图片、Claude Code `@文件`（缺口见 [provider.md](provider.md#接口语义)）；桌面未实现的页面（[desktop-ui.md §1](desktop-ui.md#1-目标与范围)，接口缺口见 [§9](desktop-ui.md#9-依赖的后端接口)） |
| M2 跨 agent | `asx read`（[client.md](client.md)）、agent 用的 skill 与本机安装（`make install`，见 [client.md](client.md#命令与-mcp)）；在自己的其他设备上查询这台机器，由 App 或 `asx remote serve` 提供，来访设备有记录、可逐台拦下（[远程查询](client.md#远程查询)） | 远程查询的手机网页、Mac 睡眠时保持可查询、一条命令同时查本机与远程、Linux 上的采集（没有文件监听，见 [architecture.md](architecture.md)）、命令行退出 `asx remote serve` 节点的登录；打包发布（由安装包提供 `asx` 命令与 skill 的安装，取代 `make install`）、文件改动事实（`--files`）、`asx mcp`、恢复会话命令（见[待定](#待定)） |
| M3–M6 | — | 全部 |

## 下一步

1. 桌面采集状态：菜单栏与 Web 共用的状态投影（[desktop-ui.md §6](desktop-ui.md#6-菜单栏与采集状态)）。
2. 按真实数据上的 `unknown_record` 诊断逐个核实 Codex、Claude Code 的未登记记录类型，登记为处理或忽略（[provider.md](provider.md#诊断分类)）；逐项补齐标为未采集的字段。

## 待定

1. 费用计算的价格表：随版本内置 LiteLLM 价格表快照（不在运行时联网获取）；在此之前费用记为“未知”。
2. MCP 依赖的选择（[client.md](client.md#待定)）。
3. 删除与回收站：先定义持久化的删除事实，避免下次对账重新采集；不允许删除 agent 原文。
4. 隐私模式、项目范围之外的采集设置与开机自启：需要独立的持久化与生命周期设计。
5. 长时间未启动提醒：需要保存上次运行时间并确认来源的保留策略；不承诺固定天数。
6. 文件改动（`asx read --files` 与会话详情）：provider 在解析时从完整工具参数提取 `FileChange{Session, TurnSeq, ItemSeq, Path, Op}`，因为存储的参数摘要只有 512 字节，不能从中猜路径；只记工具调用声明的改动，区分声明与执行结果，不读文件系统。需要改 `internal/model`、`storetest`、各 provider 的样例与 golden，并升 `ParserVersion`。
7. 恢复会话命令：由各 provider 以纯函数给出参数列表，只供用户复制，asx 从不执行；格式按官方文档核实，不运行 agent 程序（包括 `--help`）获取。
8. 收藏与置顶：需要独立的本地事实存储与排序契约，不能改派生会话记录。
9. 桌面概览、统计、诊断与导出页面，以及设置面板里的可写项：导出由 Go 端拥有保存对话框与流式写入，不把整个会话传给前端；目标路径按文件身份（不按路径前缀）排除 agent 数据目录与 asx 数据目录（含库、`-wal`/`-shm`、锁文件）。
10. 同步与分享（M3–M4）：范围、权限、待传进度、断网恢复、脱敏预览、撤销与删除一致性；默认不开启，扩大范围需二次确认，缩小范围不会自动删除已上传数据。
11. 核实 Grok Build、DeepSeek Harness 是否读取 `~/.agents/skills`（[client.md](client.md#安装)），不读的改为各自的目录或留空。
12. 菜单栏菜单的文案目前写死为英文，不随语言切换：需要 Go 端也有一份文案目录，与 `i18n/` 共用键。
