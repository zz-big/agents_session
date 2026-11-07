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
- `session_meta`（首行）：`id`、`cwd`、`git`、`cli_version`；子 agent 的 `source.subagent.thread_spawn.parent_thread_id` 指向父会话。
- 轮次：`event_msg` 的 `task_started` 开始，`task_complete` 或 `turn_aborted`（中断）结束，都带 `turn_id`。
- 条目有两套流，**只能取一套**，否则重复：
  - `event_msg` 的 `item_completed`：带 `turn_id`，`item.type` 为 `UserMessage`、`AgentMessage`、`Reasoning`、`CommandExecution`、`McpToolCall`、`FileChange`、`ContextCompaction`、`SubAgentActivity` 等。`UserMessage` 只含真实用户输入（抽样 977 条，无一是注入内容）。
  - `response_item`：模型原始输入输出（`message`、`reasoning`、`function_call` / `function_call_output`、`custom_tool_call` / `custom_tool_call_output`，调用与结果用 `call_id` 对应）。其中 `role=user` 的消息混有注入的上下文（如 AGENTS.md、应用列表），不能当作用户输入。
- 模型：`turn_context.model`。
- 用量：较新的版本有 `token_usage_record`（带 `response_id` 和 `usage`，每次响应一条，抽样 35 个压缩会话中 7 个有）；多数版本有 `event_msg` 的 `token_count`（`info.last_token_usage`）。两者是否描述同一批响应尚未核实，不得重复计数。
- 推理块的 `encrypted_content` 约占文件体积 20%，只记长度；`compacted` 记录含加密压缩块。
- 其余类型（`world_state`、`inter_agent_communication_metadata`、`thread_settings_applied` 等）忽略。

## OpenCode

- `~/.local/share/opencode/opencode.db`（SQLite），表 `session_v2`、`session_message`、`session_part`。
- 消息在生成过程中原地更新，按 `time_updated` 增量读。
- 轮次边界、token 字段：尚未核实消息数据内容。
- 同库有 `credential`、`account` 等表，**不读**。
