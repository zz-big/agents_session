# 文档索引

每类事实只在一处写；其他地方只链接，不复述。文档只写当前事实，过程与验收记录在 git 提交和 PR 中。

| 来源 | 唯一负责 |
|---|---|
| [overview.md](overview.md) | 目标、范围、约束、已定决策 |
| [roadmap.md](roadmap.md) | 各阶段当前状态、下一步、待定项 |
| [desktop-ui.md](desktop-ui.md) | 桌面应用：进程、窗口与菜单栏边界；Web 界面设计：页面、展示数据、交互；各页面依赖的后端接口与缺口 |
| [frontend.md](frontend.md) | 前端工程：组件库选择、模块与数据所有权、外部边界、构建 |
| [architecture.md](architecture.md) | 包的职责与契约位置、不变量、进程入口、provider 包内文件、依赖理由 |
| [store.md](store.md) | 最小单元与采集规范（必采、可选、派生）；建模规则（主键、未知、粒度、版本）；存储接口语义：写入、分页、筛选、搜索与中文分词、统计；SQLite 实现 |
| [provider.md](provider.md) | provider 接口、记录器、文件续读、附件、质量保障、新增 agent |
| `agents/<agent>.md` | 每个 agent 一篇：来源与身份、解析要点、记录目录、采集覆盖与已知缺口 |
| [capture.md](capture.md) | 采集：项目范围、何时解析、写入、校验、错误与调度、状态 |
| [client.md](client.md) | 命令行行为、会话读取、恢复会话、MCP |
| [privacy.md](privacy.md) | 脱敏：为什么、匹配什么、边界与重叠规则 |
| [dev.md](dev.md) | 本地开发环境：目录、命令、隔离原则；测试工具与代码规则检查的理由 |
| `AGENTS.md` | 实现者的规则：底线、代码设计、需先确认的变更、测试与文档纪律 |
| `THIRD_PARTY_NOTICES.md` | 移植代码的来源与许可证 |
| 代码 | 签名与类型（`internal/model`、`provider`、`store`）、默认值（`config`）、表结构（`store/sqlite`）；代码不写注释，用法、所有权与理由写在对应文档 |
| 测试 | 行为契约（`storetest`、`providertest`）、分层与代码规则（`archtest`） |

同步、服务端等后续阶段的设计文档在该阶段开始时新建。
