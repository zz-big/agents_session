# Codex

续读 JSONL 会话文件（含 zstd 压缩的）；核实于 CLI 0.118–0.167。

## 来源与身份

- 会话 `~/.codex/sessions/YYYY/MM/DD/rollout-<时间>-<id>.jsonl`，结束后改为同名 `.jsonl.zst`；`archived_sessions/` 全是压缩的。
- 键取文件名末尾的线程 ID；分叉文件含父头部副本，元数据取 `id` 与文件名相同的 `session_meta`。
- 标题在 `~/.codex/session_index.jsonl`（`Annotation`），最后一行为准。

## 解析要点

- 轮次按 `turn_id` 路由；评审模式没有 `task_started`，单独成一轮并保持 `open`。
- 条目只取 `item_completed` 一套流：`response_item` 混有注入上下文，同取会重复。
- 用户图片在之前 `response_item` 的 `input_image` 里；cursor 只存那一行的偏移，跨批时用 `Location.LineAt` 回读。
- 工具输出图片按 `call_id` 挂到结果，cursor 留最近 8 个结果。
- 用量：有 `token_usage_record` 只用它，否则用 `token_count`；两者合并会重复或漏报。

## 记录目录

- 忽略 `event_msg/*`：流式过程或 `item_completed` 的副本。
- 忽略 `response_item/*`：原始输入输出。
- 忽略 `event_msg/item_completed/SubAgentActivity`：子 agent 在自己的文件里采集。
- 忽略 `compacted`：加密块；压缩条目取自 `ContextCompaction`。
- 忽略不含正文的：`world_state`、`inter_agent_communication_metadata`、`thread_settings_applied`。

## 采集覆盖

- 格式里没有：`attachment.document`。
- 未采集 `attachment.file`：`local_image` 指向已删除的剪贴板文件。
- 已知缺口：`exec`、`view_image`、`wait` 等没有完成事件的工具不采集；要先证明从 `response_item` 补建不会重复。
