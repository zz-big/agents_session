# 路线图

阶段定义见 [overview.md](overview.md#阶段)。本文只记各阶段的当前状态、下一步与待定项；完成记录在 git 提交与 PR 中。

## 当前状态

| 阶段 | 已有 | 未做 |
|---|---|---|
| M0 采集 | Codex（含压缩会话）、Claude Code 增量采集；OpenCode 库快照整读（[provider.md](provider.md#opencode)）；Grok Build（原 Cursor）agent 对话记录增量采集（[provider.md](provider.md#grok-build)）；Kimi 桌面版内嵌 Kimi Code 的事件记录增量采集（[provider.md](provider.md#kimi)）；DeepSeek Harness 压缩会话日志增量采集（[provider.md](provider.md#deepseek-harness)）；FSEvents、去抖、对账、事务写入；先选项目再采集（[capture.md](capture.md#项目范围)）；全量冷启动已实测（[store.md](store.md#规模参考)） | OpenCode：附件、压缩、中断与工具耗时（[provider.md](provider.md#opencode) 的采集覆盖）；Grok Build：`meta.json` 的工作目录、旧版 IDE 库与 CLI 库（[provider.md](provider.md#grok-build)）；Kimi：子 agent、错误、压缩、附件与独立 CLI（[provider.md](provider.md#kimi)）；DeepSeek Harness：子 agent、中断、压缩、附件与 `DSH_HOME`（[provider.md](provider.md#deepseek-harness)） |
| M1 个人 | 存储层搜索、统计、导出、诊断；CLI `projects/capture/list/search/read/stats/export/status`（[client.md](client.md#命令行行为)）；桌面：选择项目文件夹、按项目分页的会话浏览、按轮折叠的连续阅读、附件（Claude Code 内联图片与文档、Codex 用户图片与 MCP 工具输出图片）的备份查看与另存、全局搜索、会话信息与复制读取命令（[desktop-ui.md](desktop-ui.md)） | 附件：Codex 中没有完成事件的工具（`exec`、`view_image` 等）及其输出图片、Claude Code `@文件`（缺口见 [provider.md](provider.md#接口语义)）；桌面：采集状态投影与菜单栏、概览、统计、诊断页、设置、导出（接口缺口见 [desktop-ui.md](desktop-ui.md#12-依赖的后端接口)） |
| M2 跨 agent | `asx read`（[client.md](client.md)）、agent 用的 skill 与本机安装（`make install`，见 [client.md](client.md#命令与-mcp)） | 打包发布、文件改动事实（`--files`）、`asx mcp`、恢复会话命令（见[待定](#待定)） |
| M3–M6 | — | 全部 |

## 下一步

1. 桌面采集状态：菜单栏与 Web 共用的状态投影（[desktop-ui.md §9.2](desktop-ui.md#92-采集控制与状态)）。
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
9. 同步与分享（M3–M4）：范围、权限、待传进度、断网恢复、脱敏预览、撤销与删除一致性；默认不开启，扩大范围需二次确认，缩小范围不会自动删除已上传数据。
