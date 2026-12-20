# Grok Build

续读 agent 对话记录 JSONL。Grok Build 是 Cursor 3.34 起改名的应用（安装包仍是 `Cursor.app`）。

## 来源与身份

- 新目录 `~/.grok/agent-host-daemon/projects/<编码目录>/agent-transcripts/<会话ID>/<会话ID>.jsonl`；旧目录 `~/.cursor/projects/` 结构相同，`subagents/` 只在旧目录；两个目录各用一个 `Layout`。
- 改名时旧会话被复制且部分重新生成，同一会话两边都有时只读新目录。少数子 agent 在新旧目录另有更长的顶层副本，读新目录那份，父会话取自旧目录 `subagents/` 里同名文件的路径。
- 标题取新目录 `sessions/<会话ID>/meta.json`（`Annotation`）。
- 工作目录优先取会话 `meta.json` 中与会话 ID 一致的唯一绝对 `workspacePaths` 路径，子会话沿用父会话归属；缺少工作目录元数据时才从助手工具参数中寻找编码后等于项目目录名的唯一上级目录。工作目录（或读取错误）纳入会话指纹，元数据变化仍经路由检查，标题更新由独立标注来源处理；归属变化时重新解析，元数据错误报告到对应会话；多个工作目录或归属冲突不猜。
- 不读旧 IDE 库 `state.vscdb`（数 GB）与 cursor-agent CLI 的 `store.db`（未核实）。

## 解析要点

- 记录没有 ID、时间戳、模型与用量；开始时间取用户正文的 `<timestamp>`，精确到分钟。
- 没有 `turn_ended` 的轮次记 `unknown`；没有 `<user_query>` 的 `user` 记录是注入。
- 用户图片取 `<image_files>` 指向的 `projects/<目录>/assets/` 副本，其他路径记引用。

## 格式依据

不开源，也没有公开格式说明；类型、内容块和结束状态只取自真实记录（核实到 3.34.14）。没见过的不登记，出现即报 `unknown_record`。记录里没有版本，守护进程目录名是内容哈希，分不出新旧，所以不声明核实版本。

## 记录目录

- 处理：`user`、`assistant`、`turn_ended`；没有忽略的类型。

## 采集覆盖

- 格式里没有：`session.repo`、`session.version`、`turn.native_id`、`turn.model`、`turn.ended_at`、`item.reasoning`、`item.compaction`、`tool.result`、`tool.ok`、`tool.duration`、`usage.tokens`、`usage.cache_read`、`usage.cache_write`、`attachment.document`、`attachment.file`。
- 未采集 `session.branch`：`SetActiveBranch` 的分支未必是会话所在分支。
- 已知缺口：中断的轮次只在 `sessions/<会话ID>/session.sqlite` 里；要读它需走库快照，并先弄清 protobuf 结构块怎样给出消息顺序，读通后工具结果、推理与中断轮次可一并补上。
