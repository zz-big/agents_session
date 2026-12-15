# OpenCode

从 SQLite 库的快照整读会话；核实于 2.3.0 至 `2.4.3`（`make dev-opencode-audit`）。

## 来源与身份

- 库 `~/.local/share/opencode/opencode.db`（WAL），只读 `session_v2`、`session_message`、`session_part`；不读 `credential`、`account` 等表。
- 每个会话一个 `Replace` 单元；库或 `-wal` 变化报 `Rescan`。
- 指纹 = 会话 `time_updated` + 消息与 part 的行数、最大 `time_updated`、`time_updated - time_created` 之和；改写行却不更新时间时发现不了。
- 最后活动取消息与 part 的最大 `time_updated`：会话行的时间也随插件授权等设置变化。
- 只读打开 WAL 库也会写 `-shm`，所以由 `internal/snapshot` 把库与 `-wal` 复制成快照再以 `query_only` 打开；复制前后大小或时间变了就重试。
- 快照目录每进程一个，退出时删除；崩溃留下的要手动删：自动清理需判断目录属于哪个在运行的进程，现在不做。
- 打开快照由 `internal/provider/dbsource` 负责，与 Antigravity 共用；只有它能导入 SQLite 驱动（`TestOnlyDbsourceOpensDatabasesAndOnlyDatabaseProvidersQueryThem`）。

## 解析要点

- 助手正文可能在 `data.content[]` 或 part 里，两处都保留。
- `system` 消息是注入的指令，不采集。
- `idle` 的 `interrupted` 记为中断；工具状态 `streaming`、`running` 表示还没有结果。
- `files[]` 里 `inline` 图片直接解码；图片移到 `blob` 表、只留 `uri` 的记 `unsupported_attachment`；`metadata.attachments[]` 记引用型附件。
- `tokens.reasoning` 是否含在 `output` 里未核实，不另记。

## 格式依据

OpenCode 开源，消息、part 与状态对照 `v2.4.3`：[session-message.ts](https://github.com/anomalyco/opencode/blob/v2.4.3/packages/schema/src/session-message.ts)、[落盘的文件引用](https://github.com/anomalyco/opencode/blob/v2.4.3/packages/core/src/session/stored.ts)。

## 记录目录

类型取自表的 `type` 列：`message/<类型>` 是 `session_message`，`part/<类型>` 是 `session_part`。

- 处理：`message/user`、`message/assistant`、`message/idle`、`part/text`、`part/reasoning`、`part/tool`。
- 忽略注入的文字：`message/system`、`message/synthetic`、`message/skill`。
- 忽略切换记录：`message/agent-switched`、`message/model-switched`、`message/location-switched`。

已知缺口（有内容，未采集）：

| 类型 | 缺什么 | 为什么没做 | 怎么补 |
|---|---|---|---|
| `message/shell` | 用户直接运行的命令与输出 | 未见过 | 出现样例后按工具调用采集 |
| `message/compaction` | 压缩摘要 | 未见过 | 出现样例后取 `completed` 的 `summary` 记为压缩条目 |

工具结果里的文件不登记，出现即报 `unknown_record`。

## 采集覆盖

- 已知缺口：`blob` 表里的用户图片不读；本机图片都在消息里，出现引用后再按摘要读取。
- 未采集 `session.branch`、`session.repo`：`project` 表与会话的对应关系未核实。
- 未采集 `item.compaction`：未见过压缩记录（见缺口表）。
- 未采集 `tool.duration`：`time.ran` 与 `time.completed` 含义未核实。
