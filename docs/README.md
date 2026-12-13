# 文档索引

每类事实只在一处写；其他地方只链接，不复述。

| 来源 | 唯一负责 | 状态 |
|---|---|---|
| [overview.md](overview.md) | 目标、范围、约束、已定决策 | 待审核 |
| [app.md](app.md) | 桌面进程、窗口与菜单栏边界 | 待审核 |
| [desktop-ui.md](desktop-ui.md) | Desktop Web 前端：页面、展示数据、交互、组件与分期设计 | 设计、J0 工程与 J-P 接线；见任务报告 |
| [plan-m0-m1.md](plan-m0-m1.md) | M0–M1 任务、顺序、待定项 | 待审核 |
| [architecture.md](architecture.md) | 包的职责、契约在哪、依赖理由、编译 | 待审核 |
| [data-model.md](data-model.md) | 建模规则：主键、未知、粒度、版本 | 待审核 |
| [provider.md](provider.md) | 各 agent 原始数据的格式事实 | 待审核 |
| [capture.md](capture.md) | 采集语义：何时解析、重置、续读；本地库的位置与访问 | 待审核 |
| [search.md](search.md) | 搜索：范围、字段、筛选、权限、中文分词 | 待审核 |
| [dev.md](dev.md) | 本地开发环境：目录、命令、隔离原则 | 待审核 |
| [client.md](client.md) | M2：会话读取能力、恢复会话、MCP | 待审核 |
| `AGENTS.md` | 实现者必须遵守的流程规则 | — |
| [tasks/](tasks/README.md) | 当前一步的任务、负责路径、完成标准 | 待审核 |
| `THIRD_PARTY_NOTICES.md` | 移植代码的来源与许可证 | — |
| 代码 | 接口与类型（`internal/model`、`provider`、`store`）、默认值（`config`）、表结构（`store/sqlite`） | — |
| 测试 | 行为契约（`storetest`、`providertest`）、分层与代码规则（`archtest`） | — |

后续文档：sync.md（M3）、privacy.md、server.md（M4）。
