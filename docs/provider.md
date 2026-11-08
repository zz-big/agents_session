# 各 agent 原始数据

接口以 `internal/provider/provider.go` 为准；文件型 provider 的行为契约以 `providertest.RunFile` 为准，OpenCode 的契约在实现时补充。本文只记各 agent 的格式事实（来自本机：Claude Code 当前版本、Codex CLI 0.157.1）；格式变化以各 provider 的测试样例为准。

## Claude Code

- 主会话：`~/.claude/projects/<编码后的 cwd>/<会话ID>.jsonl`；子 agent：`<会话ID>/subagents/agent-<id>.jsonl`。JSONL，只追加。
- 每条记录带 `sessionId`、`cwd`、`gitBranch`、`version`、`timestamp`、`uuid`、`parentUuid`、`isSidechain`。
- 相关 `type`：`user`、`assistant`、`system`；`custom-title` 给出标题；其余（`attachment`、`queue-operation`、`file-history-snapshot` 等）是元数据，忽略。
- `user` 记录多数是工具结果（`tool_result` 块，抽样约 5700 / 6100）；只有字符串或 text/image 块才是真实输入，才开新轮次。
- 一条助手消息拆成多条记录，共享 `message.id`，每条都重复带 `message.usage`（抽样 10716 条记录对应 5443 个 ID）。用量按 `message.id` 取最后一条，不能累加。
- 轮次结束：`message.stop_reason == "end_turn"`。模型：`message.model`。Token：`input_tokens`、`output_tokens`、`cache_read_input_tokens`、`cache_creation_input_tokens`。
- 会话文件默认 30 天后被 Claude Code 清理。

## Codex

以下来自本机抽样（CLI 0.118 到 0.167 共 35 个压缩会话，外加最近 40 个未压缩会话）。

**文件**
- 正在写的会话：`~/.codex/sessions/YYYY/MM/DD/rollout-<时间>-<id>.jsonl`，只追加（本机 165 个）。
- 已结束的会话被压缩为同名 `.jsonl.zst`（本机 `sessions/` 下 2860 个，`archived_sessions/` 下 149 个，后者全是压缩文件）。压缩文件不再变化；同一会话可能从 `.jsonl` 变成 `.jsonl.zst`，路径随之改变。
- 单行最长约 2.1MB。

**记录**
- 每行都有 `type`、`payload`、`timestamp`、`ordinal`（文件内递增，不重复）。
- `session_meta`（头部）：`id`、`cwd`、`git`、`cli_version`；子 agent 的 `source.subagent.thread_spawn.parent_thread_id` 指向父会话。分叉文件的头部可能先包含继承的父元数据，再包含自己的元数据；在首个轮次活动前暂存最新头部，不提前写出继承会话。
- 轮次：`event_msg` 的 `task_started` 开始，`task_complete` 或 `turn_aborted`（中断）结束，都带 `turn_id`。
- 前一轮的 `item_completed` 可能在下一轮 `task_started` 之后才到（本机 16 个文件共 28 条），按 `turn_id` 归回原来那一轮；`turn_id` 与当前轮不同的结束事件不改当前轮。评审模式的条目带一个没有 `task_started` 的 `turn_id`，单独成一轮，因为没有结束事件，这一轮一直是 `open`。`started_at` / `completed_at` 使用 Unix 秒；条目的 `completed_at_ms` 使用 Unix 毫秒。
- 条目有两套流，**只能取一套**，否则重复：
  - `event_msg` 的 `item_completed`：带 `turn_id`，`item.type` 为 `UserMessage`、`AgentMessage`、`Reasoning`、`CommandExecution`、`McpToolCall`、`FileChange`、`ContextCompaction`、`SubAgentActivity` 等。`UserMessage` 只含真实用户输入（抽样 977 条，无一是注入内容）。
  - `response_item`：模型原始输入输出（`message`、`reasoning`、`function_call` / `function_call_output`、`custom_tool_call` / `custom_tool_call_output`，调用与结果用 `call_id` 对应）。其中 `role=user` 的消息混有注入的上下文（如 AGENTS.md、应用列表），不能当作用户输入。
- 用户输入、助手正文和推理文本保留完整内容；仅工具文本截断到 64 KiB，`Bytes` 保留截断前长度。token 字段缺失或为 `null` 时保持未知，与数值 0 区分。
- 模型：`turn_context.model`。
- 用量：较新的版本有 `token_usage_record`（每次响应一条，带 `response_id`）；多数版本只有 `event_msg` 的 `token_count`（`info.last_token_usage`）。**两者不能合并去重**：`token_count` 会漏报部分响应，两边的累计值一旦出现差异就不再一致；本机 172 个带 `token_usage_record` 的会话里，`token_count` 从不早于第一条 `token_usage_record` 出现。规则：会话里出现过 `token_usage_record` 就只用它（`Key` 为 `response_id`）；否则用 `token_count`（`Key` 为 `ordinal`）：累计值与上一条相同是重复通知；累计值增长时按增长量计，因为较早格式也偶尔漏报某次响应自己的事件（本机抽查 3 个会话各有 1–2 处）；第一条或累计值下降（重置）时用 `last_token_usage`。首个轮次之前的累计值只作为起点，不计入。状态随 cursor 保存。
- 累计值不能当作核对基准：分叉或接续的会话开头就带着继承的累计值，累计值也会被重置。
- `Reasoning` 完成条目之后的原始推理记录用于补充同一条目的加密长度，不新增第二条条目；缺少对应完成条目的原始推理不单独生成条目。
- 推理块的 `encrypted_content` 约占文件体积 20%，只记长度；`compacted` 记录含加密压缩块。
- 标题不在会话文件里，而在 `~/.codex/session_index.jsonl`：每行 `id`、`thread_name`、`updated_at`，同一会话以最后一行为准（本机 641 行，只有部分会话有标题）。它是独立的来源，只产生标题记录。
- 仓库：`session_meta.git.repository_url` 原样保存；规范化标识由 `internal/repoid` 计算。
- 其余类型（`world_state`、`inter_agent_communication_metadata`、`thread_settings_applied` 等）忽略。

## OpenCode

- `~/.local/share/opencode/opencode.db`（SQLite），表 `session_v2`、`session_message`、`session_part`。
- 消息在生成过程中原地更新，按 `time_updated` 增量读。
- 轮次边界、token 字段：尚未核实消息数据内容。
- 同库有 `credential`、`account` 等表，**不读**。
