# 仓库架构

接口与类型以代码为准，依赖规则以 `internal/archtest` 为准；本文只说明每个包负责什么、契约在哪。

## 包

| 包 | 负责 | 不做 | 契约 |
|---|---|---|---|
| `internal/model` | 统一数据模型，各层共享的唯一类型来源 | 不依赖任何项目内包 | 规则见 [data-model.md](data-model.md) |
| `internal/provider` | 适配器接口 | — | 文件型：`providertest.RunFile` |
| `internal/provider/<agent>` | 发现来源，从 cursor 增量解析为 `model.Batch` | 不写库、不监听 | 同上 + golden 文件 |
| `internal/provider/all` | 已启用的 provider 清单 | — | — |
| `internal/fswatch` | 报告目录变更，事件丢失时报 Overflow | 不解析、不过滤 agent | 实现自测 |
| `internal/store` | 存储接口 | — | `storetest.Run` |
| `internal/store/sqlite` | SQLite 实现，拥有表结构及其版本 | 不调用 provider | 同上 |
| `internal/capture` | 采集调度：对账、去抖、重置、重试、并发；暂停/恢复；状态 | 不认识任何 agent 格式 | [capture.md](capture.md)；用 `testkit` + `memstore` 测 |
| `internal/export` | Markdown / JSON 导出 | — | — |
| `internal/service` | App 与命令行的唯一数据入口 | 不装配实现 | — |
| `internal/app` | 组合根：唯一认识具体实现的地方；生命周期与进程一致；数据目录写锁 | 不含业务逻辑 | 集成测试 |
| `internal/config` | 路径与默认值 | — | — |
| `internal/repoid` | 仓库地址 → 规范化标识 | 不解析 SSH 别名 | 包内测试 |
| `internal/textindex` | 搜索唯一的分词与匹配语义（中文二元） | 不依赖数据库 | 包内测试；存储由 `storetest` 搜索用例约束 |
| `cmd/asx-app` | 桌面应用入口（Wails） | — | — |
| `cmd/asx` | 只读命令行 | — | — |
| `cmd/asx-dev` | 开发工具：无界面采集、状态、搜索；不发布 | — | `make stack-test` |
| `frontend` | 前端产物内嵌（React + TS，待初始化） | — | — |

**测试支撑（只能被测试文件导入）**

| 包 | 用途 |
|---|---|
| `internal/store/storetest` | 存储契约套件 |
| `internal/provider/providertest` | 文件型适配器契约套件 + golden 工具 |
| `internal/memstore` | 内存存储，存储语义的参考实现；自身跑 `storetest` |
| `internal/testkit` | 假 provider（自身跑 `providertest`）、假 watcher、可卡住 Apply 的 store 包装；`Gate` 控制时序 |
| `internal/archtest` | 分层依赖（生产代码与测试代码分开）、代码中无中文 |

## 关键不变量

- 只有 `app` 认识具体实现；其他包只依赖接口。
- 只有 `capture` 调用 `store.Writer`。
- `model.Cursor` 只有产生它的 provider 能解读。

## 编译

```bash
make all                                          # vet + test(-race) + build，产物在 bin/
go test ./internal/provider/codex -update          # 重写 golden 文件
```

Go 1.26；macOS；Wails 需 cgo（Xcode 命令行工具）；最低 macOS 版本由 Makefile 的 `MACOS_MIN` 统一设置。

## 依赖

版本以 `go.mod` 为准。

| 依赖 | 为什么 |
|---|---|
| github.com/wailsapp/wails/v3 | 桌面应用与菜单栏，Go 原生 |
| modernc.org/sqlite | 纯 Go，免 cgo，含 FTS5 |
| github.com/klauspost/compress/zstd | 流式读取 Codex 压缩会话，BSD-3-Clause |

SQLite：一个写连接加一组只读连接（WAL），界面查询不等采集提交，慢查询也不拖住写入；写事务内每种语句只预编译一次。每类记录一张带真实列的表，行上记录产生它的来源的整数 ID（重置来源时按它删除）；过滤、排序、分页、统计汇总都在 SQL 里完成。搜索用不存副本的 FTS5 表（条目、标题各一张），文本只在记录表里存一份；工具结果只索引开头 2KB。实测本机全部 Codex 数据：库 1.5GB（其中条目原文 1.2GB），常用词搜索 60–250ms（不含进程启动）。

采集引擎内部：`engine.go` 负责公开控制和并发安全的状态快照，`scheduler.go` 的私有 `runState` 由 `Run` 单独拥有，负责监听、对账、队列及完成处理；`batch.go` 负责单批解析与事务提交。并发数从活动任务表推导，避免重复计数。

Codex 内部：`parse.go` 负责只读流和批次边界，`cursor.go` 负责持久化状态编码，`state.go` 按轮次 ID 路由事件，`turn.go` 负责轮次内条目与工具关联，`usage.go` 负责两种用量流。结束事件、模型和用量与条目使用同一套轮次身份。

搜索摘要在 SQLite 行扫描时立即生成；一页仅保留命中元数据和摘要，不累积整页正文。单条正文仍需读入内存；这不是单条文本内存硬上限。

## 扩展

- **新增 agent**：实现 `provider.Provider`，按 `AGENTS.md` 的 provider 规则测试（文件型通过 `providertest.RunFile`）；在 `provider/all` 登记；在 `archtest` 的 `provider/all` 规则中加入。
- **新增界面功能**：在 `service` 加方法，Wails 绑定和命令行共用。
- **改表结构**：在 `store/sqlite` 升版本；派生数据重建，不做原地迁移。
