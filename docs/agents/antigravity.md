# Antigravity

续读每个会话另写的明文 JSONL；工作目录、标题与父会话取自汇总库的快照。

## 来源与身份

- 会话 `~/.gemini/<应用>/brain/<会话ID>/.system_generated/logs/transcript_full.jsonl`，`<应用>` 为 `antigravity`（桌面版）或 `antigravity-cli`（命令行 `agy`）；会话 ID 取目录名。
- 不读同目录的 `transcript.jsonl`（精简版）与 `chunks/`（同一内容的分片）。
- 不读会话库 `conversations/<会话ID>.db`：步骤是没有公开定义的 protobuf，字段含义只能猜；明文记录已有全部正文。
- 工作目录取 `<应用>/conversation_summaries.db` 的 `workspace_uris` 里第一个本机目录，父会话取 `parent_conversation_id`，标题取 `title`。三者计入会话的指纹，任一变化就重读整个会话。
- 标题随会话一起写，不另作 `Annotation`：汇总库先于会话归属确定时，`Annotation` 的标题会被范围过滤丢掉且不重试。
- 两个应用的库会互相列出对方的会话且可能过时，只认 `app_data_dir` 是自己或为空的行。
- 一个应用的汇总库读不了时，只有它的会话归属读不到并会重试，另一个应用照常采集。
- 已知限制：会话先于汇总行出现时归属未知，到记录文件再次写入或下次对账才采：汇总库一直开着，macOS 不为它报事件。
- 已知限制：自带文档提到 IDE 版用 `antigravity-ide`，本机没有样例，不读也不报；出现后核对结构再加进 `apps`。

## 解析要点

- 用户正文在 `<USER_REQUEST>` 里，后面的时间与设置变化是注入的；没有这个标签的整段保留。
- 工具结果没有调用 ID，按顺序与上一条回复里的调用配对；依据是会话库里每一步的工具名，本机 913 个调用全部对上。
- 结果开头的 `Created At`、`Completed At` 行去掉。`RUNNING` 是命令已转到后台，这条记录不再更新，按成功记。
- 没有轮次结束记录：不带工具调用的回复结束一轮（自带的 `swarm_board` 说明用同一规则），记为完成。之后由后台命令唤醒的回复另开一轮，没有用户输入。
- `input_tokens` 不含缓存，`output_tokens` 含推理；压缩另有一次用量。
- 图片读 `.user_uploaded/` 里的副本，其他路径记引用。

## 格式依据

不开源，也没有公开格式说明；类型与枚举值只取自桌面版 2.40.1 与同期命令行版的真实记录（4 个会话）。没见过的不登记，出现即报 `unknown_record`。记录里没有版本，所以不声明核实版本。

## 记录目录

- 处理：`USER_INPUT`、`PLANNER_RESPONSE`、`GENERIC`、`CHECKPOINT`。
- 忽略 `ERROR_MESSAGE`：请求模型失败的提示，之后会自动重试，分不出哪次是最后一次。

已知缺口（有内容，未采集）：

| 类型 | 缺什么 | 为什么没做 | 怎么补 |
|---|---|---|---|
| `SYSTEM_MESSAGE` | 后台命令结束时的输出 | 与注入的提醒混在同一类型里，只能靠正文区分 | 样例更多后按 `[Message]` 开头识别，记为对应命令的结果 |

## 采集覆盖

- 格式里没有：`session.version`、`turn.native_id`、`usage.cache_write`。
- 未采集 `session.branch`、`session.repo`：只在会话库的 protobuf 里。
- 未采集 `turn.interrupted`、`turn.error`：记录里没有标记，这样的轮次记 `unknown`。
- 未采集 `tool.duration`：记录里的起止时间只精确到秒，多数工具会成为 0。
- 未采集 `attachment.document`、`attachment.file`：未见过。
- 已知缺口：过长的工具输出在记录里已截断，全文在同目录 `steps/<序号>/output.txt`；补采要先核对截断提示的格式与文件对应关系。
