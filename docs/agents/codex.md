# Codex

续读 JSONL 会话文件（含 zstd 压缩的）；核实于 CLI 0.118 至 `0.177.4`。

## 来源与身份

- 会话 `~/.codex/sessions/YYYY/MM/DD/rollout-<时间>-<id>.jsonl`，结束后改为同名 `.jsonl.zst`；`archived_sessions/` 全是压缩的。
- 键取文件名末尾的线程 ID；分叉文件含父头部副本，元数据取 `id` 与文件名相同的 `session_meta`。
- 标题在 `~/.codex/session_index.jsonl`（`Annotation`），最后一行为准。

## 解析要点

- 轮次按 `turn_id` 路由；评审模式没有 `task_started`，单独成一轮并保持 `open`。
- 条目只取 `item_completed` 一套流：`response_item` 混有注入上下文，同取会重复。
- 用户图片在之前 `response_item` 的 `input_image` 里；cursor 只存那一行的偏移，跨批时用 `Location.LineAt` 回读。
- 工具输出图片按 `call_id` 挂到结果，cursor 留最近 8 个结果。
- 图片生成（`Extension` 的 `image_gen.generation`）的图片取自条目自己的 `result`，`exec` 输出里的副本不再取。
- 图片查看（`ImageView`）只有路径，图片在外层 `exec` 的输出里，两者没有共同 ID：两次工具输出之间只有这一个图片条目，且输出只有一张图片时才挂上，否则只记调用与结果。
- 用量：有 `token_usage_record` 只用它，否则用 `token_count`；两者合并会重复或漏报。

## 格式依据

Codex 开源，类型与枚举值对照 `rust-v0.177.4`（`50c90d2e`）：

- 哪些记录会落盘：[policy.rs](https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/rollout/src/policy.rs)；外层类型：[rollout_payload.rs](https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/history/src/rollout_payload.rs)。
- 条目与状态：[items.rs](https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/protocol/src/items.rs)、[扩展条目](https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/ext/items/src/lib.rs)；事件与结束原因：[protocol.rs](https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/protocol/src/protocol.rs)；模型输入输出：[models.rs](https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/protocol/src/models.rs)。
- 不落盘的事件不登记，出现即报 `unknown_record`。

## 记录目录

忽略（无需采集）：

- 已采集条目的副本：`response_item/web_search_call`。
- 子 agent 在自己的文件里采集：`event_msg/item_completed/SubAgentActivity`。
- 压缩的加密块，条目取自 `ContextCompaction`：`compacted`、`response_item/compaction`、`response_item/context_compaction`。
- 工具清单与查找：`response_item/additional_tools`、`response_item/tool_search_call`、`response_item/tool_search_output`、`dynamic_tools_updated`。
- 等待，没有内容：`event_msg/item_completed/Extension/clock.sleep`。
- 状态与配置：`world_state`、`retained_context`、`security_risk_score`、`inter_agent_communication_metadata`、`response_item/configuration_update`、`event_msg/thread_goal_updated`、`event_msg/thread_settings_applied`、`event_msg/raw_response_completed`。

已知缺口（有内容，未采集）：

| 类型 | 缺什么 | 为什么没做 | 怎么补 |
|---|---|---|---|
| `response_item/function_call`、`response_item/custom_tool_call`、`response_item/local_shell_call` | `exec`、`wait`、旧版 `view_image` 等没有完成事件的工具调用 | 多数调用另有完成事件，直接采会重复 | 证明调用与完成条目如何对应，只补没有完成事件的 |
| `event_msg/item_completed/Extension/web.search` | 独立网页搜索的查询与结果 | 尚未实现 | 按 `WebSearch` 的方式采集 |
| `event_msg/item_completed/DynamicToolCall`、`event_msg/item_completed/FunctionCallOutput` | 动态工具的调用与结果、单独落盘的工具输出 | 样例少，与其他条目的对应关系未核实 | 核对真实样例后按工具条目采集 |
| `event_msg/item_completed/ImageGeneration`、`response_item/image_generation_call` | 托管图片生成 | 未见过 | 出现样例后与扩展图片生成共用处理 |
| `event_msg/item_completed/Plan`、`event_msg/item_completed/HookPrompt` | 计划正文、hook 注入的提示 | 未见过 | 出现样例后确认是否另有副本 |
| `event_msg/item_completed/EnteredReviewMode`、`event_msg/item_completed/ExitedReviewMode` | 评审目标与评审结论 | 结论是否也在助手消息里未核实 | 核对后补结论或改为忽略 |
| `response_item/agent_message`、`inter_agent_communication` | agent 之间的消息 | 是否已在子 agent 文件里采到未核实 | 核对后补采或改为忽略 |
| `event_msg/thread_rolled_back` | 回退：被撤销的轮次仍会显示 | 未见过 | 出现样例后标记或移除被撤销的轮次 |
| `realtime_item` | 实时语音会话的内容 | 未见过 | 出现样例后再定 |
| `event_msg/user_message`、`event_msg/agent_message`、`event_msg/agent_reasoning`、`event_msg/agent_reasoning_raw_content`、`event_msg/entered_review_mode`、`event_msg/exited_review_mode`、`event_msg/patch_apply_end`、`event_msg/context_compacted`、`event_msg/mcp_tool_call_end`、`event_msg/web_search_end`、`event_msg/image_generation_end`、`event_msg/sub_agent_activity` | `history_mode` 为 `legacy` 的会话：正文只在这些事件里，几乎采不到内容 | 本机会话都是 `paginated` | 出现 `legacy` 会话后按模式另走一套解析 |

## 采集覆盖

- 格式里没有：`attachment.document`。
- 未采集 `attachment.file`：`local_image` 指向已删除的剪贴板文件。
- 已知缺口：一次 `exec` 里查看多张图片，或图片到后续 `wait` 的输出里才出现时，不挂附件；格式没有给出对应关系，按顺序猜会挂错，等条目带上调用 ID 再补。
