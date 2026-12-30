# Pi

续读 Pi（`pi-coding-agent`）的树状 JSONL 会话文件；核实于会话格式版本 `3`。

## 来源与身份

- 会话 `~/.pi/agent/sessions/<编码后的 cwd>/<时间戳>_<会话ID>.jsonl`，键取文件名中下划线后的会话 ID（无下划线时取文件名去后缀），不跟随 `PI_CODING_AGENT_DIR`、`PI_CODING_AGENT_SESSION_DIR`。
- 首行 `session` 头的 `id` 与文件名提取的键不一致时记 `identity_conflict`；工作目录取首行 `cwd`，`/fork` 产生的 `parentSession` 路径提取父会话 ID 记为 `ParentID`。

## 解析要点

- Pi 会话按 `id` 与 `parentId` 组织成树。asx 按文件追加顺序增量续读，经 `parentId` 与 `toolCallId` 查找表把助手回复、工具结果与压缩摘要归属到对应轮次，并保留全部历史分支的轮次；被忽略的记录也记录锚点以维持父链。
- `message/user` 开新轮次，前一个未结束轮次记 `unknown`；正文支持纯字符串与 `text`/`image` 数组，内联 base64 图片挂在条目上。
- `message/assistant` 采集 `text`、`thinking`（含 `thinkingSignature` 隐藏字节数）与 `toolCall`；模型优先取 `responseModel`，否则取 `model`；用量按 `responseId`（缺失时用条目 `id` 或偏移）写入。
- 结束原因：`stop` 记完成、`error` 记出错、`aborted` 记中断、`toolUse` 保持轮次打开、`length` 记 `unknown`；缺少 `stopReason` 时报 `unknown_record`。
- `message/toolResult` 按 `toolCallId` 配对工具调用，采集文本、内联图片、`isError` 与 `durationMs`；`compaction` 记为压缩条目；`session_info` 的 `name` 覆盖会话标题，未设置时以首条非空用户输入压缩空白并截断至 80 字符作为默认标题。

## 格式依据

Pi 开源，类型与枚举值对照 `pi-mono`（`packages/coding-agent/src/core/session-manager.ts`、`packages/coding-agent/src/core/messages.ts` 与 `packages/ai/src/types.ts`）并经本机 `~/.pi/agent/sessions/` 真实记录以 `make dev-check` 核实，会话格式版本 `3`（`CURRENT_SESSION_VERSION = 3`）。

## 记录目录

- 处理：`session`、`session_info`、`compaction`、`message/user`、`message/assistant`、`message/toolResult`。
- 忽略状态与元数据：`model_change`（模型以每条助手消息为准）、`thinking_level_change`（推理深度开关，无对话正文）、`label`（条目书签）、`custom`（扩展私有状态，不进入模型上下文）、`usage`（助手消息外的辅助用量记录，如缓存预热）、`message/system`（系统提示词分段与新增工具清单，无对话正文）。

已知缺口（有内容，未采集）：

| 类型 | 缺什么 | 为什么没做 | 怎么补 |
|---|---|---|---|
| `branch_summary` | `/tree` 切换分支时生成的旧分支摘要 | 模型尚未区分会话内分支拓扑 | 出现真实样例后按压缩或分支摘要条目采集 |
| `context_edit` | 对早期条目的追加式上下文省略或替换 | 原始历史保持不变，应用改写需回写或标记历史条目 | 核实真实样例与展示语义后再决定是否改写对应条目 |
| `custom_message` | 扩展注入模型上下文的自定义消息 | 内容结构随扩展而异，未核实真实样例 | 出现真实样例后按文本或自定义条目采集 |
| `message/bashExecution` | 用户通过 `!` 直接执行的终端命令与输出 | 不属于模型工具调用，未核实与轮次的归属关系 | 出现真实样例后按用户输入与命令输出采集 |
| `message/hookMessage` | v2 历史格式中 hook 注入的消息 | v3 已统一为 `custom_message`，未见过旧版真实样例 | 出现 v2 样例后与 `custom_message` 一并补采 |

## 采集覆盖

- 格式里没有：`session.branch`、`session.repo`、`session.version`（头里的 `version` 是日志格式版本，不是程序版本）、`attachment.document`、`attachment.file`。
