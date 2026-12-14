# Grok Build

续读 agent 对话记录 JSONL。Grok Build 是 Cursor 3.34 起改名的应用（安装包仍是 `Cursor.app`）。

## 来源与身份

- 新目录 `~/.grok/agent-host-daemon/projects/<编码目录>/agent-transcripts/<会话ID>/<会话ID>.jsonl`；旧目录 `~/.cursor/projects/` 结构相同，子 agent 只在旧目录；两个目录各用一个 `Layout`。
- 改名时旧会话被复制且部分重新生成，同一主会话两边都有时只读新目录。
- 标题取新目录 `sessions/<会话ID>/meta.json`（`Annotation`）。
- 工作目录不在记录里：取助手工具参数中编码后等于项目目录名的唯一上级目录；找不到则归属未知，矛盾记 `identity_conflict`。
- 不读旧 IDE 库 `state.vscdb`（数 GB）与 cursor-agent CLI 的 `store.db`（未核实）。

## 解析要点

- 记录没有 ID、时间戳、模型与用量；开始时间取用户正文的 `<timestamp>`，精确到分钟。
- 没有 `turn_ended` 的轮次记 `unknown`；没有 `<user_query>` 的 `user` 记录是注入。
- 用户图片取 `<image_files>` 指向的 `projects/<目录>/assets/` 副本，其他路径记引用。

## 记录目录

- 处理：`user`、`assistant`、`turn_ended`；没有忽略的类型。

## 采集覆盖

- 格式里没有：`session.repo`、`session.version`、`turn.native_id`、`turn.model`、`turn.ended_at`、`item.reasoning`、`item.compaction`、`tool.result`、`tool.ok`、`tool.duration`、`usage.tokens`、`usage.cache_read`、`usage.cache_write`、`attachment.document`、`attachment.file`。
- 未采集 `session.branch`：`SetActiveBranch` 的分支未必是会话所在分支。
- 已知缺口：中断的轮次只在 `sessions/<会话ID>/session.sqlite` 里；要读它需走库快照，并先弄清 protobuf 结构块怎样给出消息顺序，读通后工具结果、推理与中断轮次可一并补上。
