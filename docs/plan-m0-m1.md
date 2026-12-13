# M0–M1 计划

## 范围

- **M0 采集**：Claude Code、Codex 的增量采集入库。OpenCode 暂缓，方案见 [architecture.md](architecture.md) 的“数据库型 provider”。
- **M1 个人工具**：搜索、统计、导出、诊断；App 面板；命令行。按 [overview.md](overview.md) 的定位做薄：每个面板只做到可用，交互与组件方向见 [desktop-ui.md](desktop-ui.md)，不追功能广度；为 M2 会话读取和 M3–M4 分享铺底的部分（会话详情、导出、诊断）优先。
- **不含**：会话读取（`asx read`）、MCP、恢复会话（M2）；上传和同步（M3）。

## 任务

| # | 任务 | 依赖 | 完成标准 |
|---|---|---|---|
| 1 | 工程骨架：Go 模块、Wails v3 应用、单进程、菜单栏 | — | 能启动、隐藏到菜单栏、Cmd+Q 退出全部 |
| 2 | 数据模型 + SQLite 表结构与版本管理 | 1 | 删库后能自动建表 |
| 3 | Provider 接口 + Codex（含压缩会话） | 2 | 测试样例全部通过 |
| 4 | Claude Code | 3 | 同上，含拆分的助手记录 |
| 5 | OpenCode（暂缓） | 3 | 同上，含消息原地更新 |
| 6 | 采集引擎：FSEvents、去抖、对账、事务写入 | 3 | 杀进程后重启，数据不重不漏 |
| 7 | 补齐实测：本机全部历史（约 2.3G） | 4、6 | 记录耗时、库大小、CPU 和内存峰值；补齐期间正常使用 agent 无感 |
| 8 | 搜索：见 [search.md](search.md) | 7 | 中文两字词、英文关键词都能搜到并定位到轮次 |
| 9 | 统计：按 agent、模型、仓库、时间（存储层已实现，见 `store.StatsQuery`） | 7 | "未知"单独显示 |
| 10 | 导出：Markdown、JSON | 7 | 导出内容与详情页一致 |
| 11 | 诊断：agent 检测、解析失败、日志 | 6 | 坏行可在面板中看到 |
| 12 | App 面板：概览、列表、详情、搜索、统计、诊断、设置 | 8–11 | 对应 [app.md](app.md) 中 M1 各项 |
| 13 | 命令行：`search` `show` `stats` `export` `status` `doctor` | 8–11 | 只读打开数据库，App 未运行也能用 |

建议顺序：1 → 2 → 3 → 6 → 4 → 7 → 8–11 → 12、13（5 暂缓）。先打通一家的完整链路，再加其他家。

## 待定

1. 前端方向已选方案 A：React + TypeScript + Vite，shadcn/ui 与按需 AI Elements。先验证静态资源内嵌、Wails 绑定、长会话与分页，再固定具体依赖版本；不再以 Svelte/kit-ui 组件复用作为前置。设计与能力边界见 [desktop-ui.md](desktop-ui.md)，实施分期见 [任务 J](tasks/J-desktop-ui.md)。
2. 费用计算的价格表：随版本内置 LiteLLM 价格表快照（agentsview 的做法，但不在运行时联网获取）；在此之前费用记为"未知"。
