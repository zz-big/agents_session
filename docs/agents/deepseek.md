# DeepSeek Harness

按解压流续读 zstd 压缩的会话日志；核实于桌面版 0.3.0-rc.1（日志版本 4）。

## 来源与身份

- 会话 `~/.dsh/sessions/<编码目录>/session-<UUID>/session.v4.jsonl.zstd`，每次追加一个 zstd 帧；不跟随 `DSH_HOME`。
- 键取目录名，与首行 `session` 的 `id` 不同记 `identity_conflict`；工作目录取首行 `cwd`。

## 解析要点

- `user/message` 只有 `source.kind` 为 `user` 的是输入。
- 图片按 `sha256:` 摘要读 `~/.dsh/attachments/v1/objects/` 并校验摘要。
- 工具耗时只有后台作业有（`job/settled`）；`inputTokens` 不含缓存；模型以 `source.model` 为准。

## 记录目录

- 忽略副本：`agent/inbox/spliced`、`job/registered`、`model/selection`、`assistant/attempt`。
- 忽略不含正文的：`system/message`、`step/start`、`step/end`、`request/context`、`session/title-llm-request`、`session/end-seed`、`session-log-deepseek/delivery-accepted`、`permission/preset`、`sandbox/mode`、`approval/policy`。

## 采集覆盖

- 格式里没有：`session.branch`、`session.repo`、`session.version`。
- 未采集 `session.parent`：`delegationDepth` 所见都是 0。
- 未采集 `turn.interrupted`、`item.compaction`：未见过。
- 未采集 `attachment.document`、`attachment.file`：本机文件只以正文 `@"<路径>"` 出现，与手写提及分不开。
