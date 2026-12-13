# 路线图

阶段定义见 [overview.md](overview.md#阶段)。本文只记各阶段的当前状态、下一步与待定项；完成记录在 git 提交与 PR 中。

## 当前状态

| 阶段 | 已有 | 未做 |
|---|---|---|
| M0 采集 | Codex（含压缩会话）、Claude Code 增量采集；FSEvents、去抖、对账、事务写入；先选项目再采集（[capture.md](capture.md#项目范围)）；全量冷启动已实测（[architecture.md](architecture.md#依赖)） | OpenCode：数据库型 provider，方案见 [architecture.md](architecture.md#数据库型-provider计划opencode-实现前确定) |
| M1 个人 | 存储层搜索、统计、导出、诊断；只读 CLI `list/search/show/stats/export/status/doctor`（[dev.md](dev.md#产品-cli)）；桌面：项目选择、会话浏览与连续阅读、全局搜索（[desktop-ui.md](desktop-ui.md)） | 桌面：项目目录内精确分页、采集状态投影与菜单栏、概览、统计、诊断页、设置、导出与复制命令 |
| M2 跨 agent | `asx read`（[client.md](client.md)） | 文件改动事实（`--files`）、`asx mcp`、恢复会话命令 |
| M3–M6 | — | 全部 |

## 下一步

1. 桌面采集状态：菜单栏与 Web 共用的状态投影（[desktop-ui.md §9.2](desktop-ui.md#92-采集控制与状态)）。
2. 项目目录索引与目录内精确分页的存储契约（[desktop-ui.md §3](desktop-ui.md#3-会话列表)）。
3. 把 `internal/app` 中的 `ProjectService` 移到 `service`，`app` 只装配（[architecture.md](architecture.md#包)）。

## 待定

1. 费用计算的价格表：随版本内置 LiteLLM 价格表快照（不在运行时联网获取）；在此之前费用记为“未知”。
2. MCP 依赖的选择（[client.md](client.md#待定)）。
