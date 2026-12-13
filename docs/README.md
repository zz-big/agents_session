# 文档索引

每类事实只在一处写；其他地方只链接，不复述。文档只写当前事实，过程与验收记录在 git 提交和 PR 中。

| 来源 | 唯一负责 |
|---|---|
| [overview.md](overview.md) | 目标、范围、约束、已定决策 |
| [roadmap.md](roadmap.md) | 各阶段当前状态、下一步、待定项 |
| [app.md](app.md) | 桌面进程、窗口与菜单栏边界 |
| [desktop-ui.md](desktop-ui.md) | Desktop Web 前端：页面、展示数据、交互、组件与模块所有权 |
| [architecture.md](architecture.md) | 包的职责、契约在哪、进程与生命周期、代码规则检查、依赖理由、编译 |
| [data-model.md](data-model.md) | 建模规则：主键、未知、粒度、版本 |
| [store.md](store.md) | 存储接口语义：写入、分页、筛选、搜索排序、统计 |
| [provider.md](provider.md) | provider 接口语义与文件续读；各 agent 原始数据的格式事实 |
| [capture.md](capture.md) | 采集语义：项目范围、何时解析、重置、续读；本地库的位置与访问 |
| [search.md](search.md) | 搜索：范围、字段、筛选、权限、中文分词 |
| [client.md](client.md) | 命令行行为、会话读取、恢复会话、MCP |
| [dev.md](dev.md) | 本地开发环境：目录、命令、隔离原则 |
| `AGENTS.md` | 实现者必须遵守的流程规则 |
| `THIRD_PARTY_NOTICES.md` | 移植代码的来源与许可证 |
| 代码 | 签名与类型（`internal/model`、`provider`、`store`）、默认值（`config`）、表结构（`store/sqlite`）；代码不写注释，用法、所有权与理由写在对应文档 |
| 测试 | 行为契约（`storetest`、`providertest`）、分层与代码规则（`archtest`） |

后续文档：sync.md（M3）、privacy.md、server.md（M4）。
