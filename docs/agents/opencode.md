# OpenCode

从 SQLite 库的快照整读会话；核实于 2.3.0 与 2.4.3（`make dev-opencode-audit`）。

## 来源与身份

- 库 `~/.local/share/opencode/opencode.db`（WAL），只读 `session_v2`、`session_message`、`session_part`；不读 `credential`、`account` 等表。
- 每个会话一个 `Replace` 单元；库或 `-wal` 变化报 `Rescan`。
- 指纹 = 会话 `time_updated` + 消息与 part 的行数、最大 `time_updated`、`time_updated - time_created` 之和；改写行却不更新时间时发现不了。
- 最后活动取消息与 part 的最大 `time_updated`：会话行的时间也随插件授权等设置变化。
- 只读打开 WAL 库也会写 `-shm`，所以由 `internal/snapshot` 把库与 `-wal` 复制成快照再以 `query_only` 打开；复制前后大小或时间变了就重试。
- 快照目录每进程一个，退出时删除；崩溃留下的要手动删：自动清理需判断目录属于哪个在运行的进程，现在不做。
- opencode 是唯一可导入 `database/sql` 的 provider 包；出现第二个数据库型 agent 时再抽公共包。

## 解析要点

- 助手正文可能在 `data.content[]` 或 part 里，两处都保留。
- `files[]` 里 `inline` 图片直接解码；`metadata.attachments[]` 记引用型附件。
- `tokens.reasoning` 是否含在 `output` 里未核实，不另记。

## 记录目录

- 无：按表列读取，没有逐行记录类型。

## 采集覆盖

- 未采集 `session.branch`、`session.repo`：`project` 表与会话的对应关系未核实。
- 未采集 `turn.interrupted`：只见过 `succeeded`、`failed`。
- 未采集 `item.compaction`：未见过压缩记录。
- 未采集 `tool.duration`：`time.ran` 与 `time.completed` 含义未核实。
