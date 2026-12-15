# Claude Code

续读 `~/.claude/projects/` 下的 JSONL 会话文件。

## 来源与身份

- 主会话 `~/.claude/projects/<编码后的 cwd>/<会话ID>.jsonl`，键取文件名；恢复到新文件的会话沿用原 `sessionId`。
- 子 agent `<父会话ID>/subagents/agent-<agentID>.jsonl`，键 `<父会话ID>/agent-<agentID>`；标题取同目录 `.meta.json` 的 `description`（`Annotation`）。
- 工作目录取第一条记录的 `cwd`，中途 `cd` 不改归属。

## 解析要点

- 只有真实文本、图片、文档开轮次；工具结果、`isMeta`、注入、命令输出不是输入；斜杠命令记为 `/名称 参数`。
- 主文件排除 `isSidechain`，子文件保留。
- 响应按 `message.id` 固定轮次，工具结果固定到调用轮次；`parentUuid` 只决定新响应的上下文；被忽略的记录也解码公共头，父链不断。
- 排队输入（`attachment/queued_command`）经 `source_uuid`、`delivery_id`、`promptId` 并入同一输入，矛盾记 `identity_conflict`。
- `message.usage` 后到覆盖；块的新版本经 `Replace` 改写。
- `<persisted-output>` 预览换成本会话 `tool-results/` 里的全文（4 MiB 以内）；读不了保留预览并记诊断。
- cursor 查找表不按轮次回收（真实数据常回溯几十轮），键存 8 字节摘要。

## 格式依据

Claude Code 不开源，类型与枚举值只取自真实记录（核实到 `2.1.345`）；没见过的不登记，出现即报 `unknown_record`，包括新的 `system` 子类型、内容块和结束原因。

## 记录目录

- 处理：`user`、`assistant`、`system`、`custom-title`、`attachment/queued_command`。
- 忽略注入的上下文与提醒：`attachment/agent_listing_delta`、`attachment/auto_mode`、`attachment/compact_file_reference`、`attachment/date`、`attachment/edited_text_file`、`attachment/environment`、`attachment/hook_additional_context`、`attachment/instructions`、`attachment/invoked_skills`、`attachment/mcp_instructions_delta`、`attachment/model`、`attachment/nested_memory`、`attachment/read_truncation_notice`、`attachment/remote_session_change`、`attachment/session_context`、`attachment/silent_turn_reminder`、`attachment/skill_listing`、`attachment/task_status`、`attachment/total_tokens_reminder`。
- 忽略附件里的工具清单、权限与请求状态：`attachment/command_permissions`、`attachment/credential_org`、`attachment/deferred_tools_delta`、`attachment/deferred_tools_record`、`attachment/hook_success`、`attachment/prompt_snapshot`、`attachment/thinking_drop`。
- 忽略元数据与状态：`agent-name`、`api-request`、`api-request-blob`、`api-request-shape`、`api-request-route`、`atis-latch`、`cost-state`、`data-flow-records`、`denial-counts`、`derived-from`（压缩后指回本会话）、`file-history-delta`、`file-history-snapshot`、`last-prompt`、`mode`、`pr-link`、`queue-operation`、`relocated`、`tools-used`、`worktree-state`。
- `system` 只用 `compact_boundary`；其余见过的子类型是状态或命令输出，不采集。

已知缺口（有内容，未采集）：

| 类型 | 缺什么 | 为什么没做 | 怎么补 |
|---|---|---|---|
| `attachment/file` | 附加到上下文的文件内容 | 所见都是压缩后自动重读的，对应不到哪次 `@` | 出现能对应到输入的样例后挂到该输入 |

## 采集覆盖

- 格式里没有：`session.repo`、`turn.error`。
- 未采集 `attachment.file`：见缺口表 `attachment/file`。
- 未采集 `tool.duration`：`toolUseResult` 的耗时字段未核实。
- 已知缺口：在另一目录恢复会话可能写出同名文件，两者共用一个键；未见过，出现时用 `make dev-claude-audit MODE=duplicates`（[dev.md](../dev.md#命令)）判断留哪个。
