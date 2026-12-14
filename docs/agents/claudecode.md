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

## 记录目录

- 处理：`user`、`assistant`、`system`、`custom-title`、`attachment/queued_command`。
- 忽略注入：`attachment/*`。
- 忽略元数据与状态：`agent-name`、`api-request`、`api-request-blob`、`api-request-shape`、`atis-latch`、`cost-state`、`file-history-delta`、`file-history-snapshot`、`last-prompt`、`mode`、`pr-link`、`queue-operation`、`relocated`、`tools-used`、`worktree-state`。

## 采集覆盖

- 格式里没有：`session.repo`、`turn.error`。
- 未采集 `attachment.file`：所见 `@文件` 附件都是压缩后自动重读的，对应不到哪次 `@`。
- 未采集 `tool.duration`：`toolUseResult` 的耗时字段未核实。
- 已知缺口：在另一目录恢复会话可能写出同名文件，两者共用一个键；未见过，出现时用 `make dev-claude-audit MODE=duplicates`（[dev.md](../dev.md#命令)）判断留哪个。
