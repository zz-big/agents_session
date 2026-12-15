# DeepSeek Harness

按解压流续读 zstd 压缩的会话日志；核实于桌面版 0.3.0-rc.1（日志版本 `4`）。

## 来源与身份

- 会话 `~/.dsh/sessions/<编码目录>/session-<UUID>/session.v4.jsonl.zstd`，每次追加一个 zstd 帧；不跟随 `DSH_HOME`。
- 文件名里的数字是日志版本。agent 升级日志版本时在旁边写新文件，旧文件原样保留，只认编号最大的；asx 只解析 `v4`，更高的版本报来源错误，已采到的 `v4` 内容保留。
- 键取目录名，与首行 `session` 的 `id` 不同记 `identity_conflict`；工作目录取首行 `cwd`。

## 解析要点

- `user/message` 只有 `source.kind` 为 `user` 的是输入；`skill-invocation` 是注入的技能正文，用户输入的命令另有一条 `user`。
- 图片按 `sha256:` 摘要读 `~/.dsh/attachments/v1/objects/` 并校验摘要。
- 工具耗时只有后台作业有（`job/settled`）；`inputTokens` 不含缓存；模型以 `source.model` 为准。

- 结束原因：`aborted`、`interrupted` 记为中断；`blocked`、`max-tokens`、`forked` 没有对应的结束状态，记 `unknown`。
- 其他会话、团队、IM、webhook、定时任务等来源的 `user/message` 不登记，出现即报 `unknown_record`。

## 格式依据

DeepSeek Harness 开源，类型与枚举值对照 `dsh-v0.3.0-rc.1`（`bb6cdc38`）：

- 全部记录类型：[known-event-types.ts](https://github.com/deepseek-ai/deepseek-harness/blob/dsh-v0.3.0-rc.1/packages/core/session/src/known-event-types.ts)；结束原因：[types.ts](https://github.com/deepseek-ai/deepseek-harness/blob/dsh-v0.3.0-rc.1/packages/core/session/src/types.ts)；内容块：[types.ts](https://github.com/deepseek-ai/deepseek-harness/blob/dsh-v0.3.0-rc.1/packages/llm/llm/src/types.ts)。
- `user/message` 的来源由各包向 `MessageSourceMap` 登记，没有集中清单。

- 文件名与并存规则：[architecture.md](https://github.com/deepseek-ai/deepseek-harness/blob/dsh-v0.3.0-rc.1/docs/architecture.md)。
- 已知限制：只有 `v3` 及更早日志的会话、关闭压缩后写的 `.jsonl` 都不读也不报，本机没有样例。旧会话在 agent 里继续一次就会写出 `v4`；未压缩的等出现样例后加一个不解压的来源。

## 记录目录

- 处理：`session`、`turn/start`、`turn/end`、`user/message`、`assistant/message`、`tool/call`、`tool/result`、`job/settled`、`session/title`、`request/header`。
- 忽略副本：`agent/inbox/spliced`、`job/registered`、`model/selection`、`assistant/attempt`。
- 忽略不含正文的：`system/message`、`developer/message`（工具清单变化）、`step/start`、`step/end`、`request/context`、`session/title-llm-request`、`session/end-seed`、`session-log-deepseek/delivery-accepted`、`permission/preset`、`sandbox/mode`、`approval/policy`。
- 忽略源码里有、未见过的状态：`agent-preset/selected`、`approval/asked`、`approval/decided`、`compaction/start`、`compaction/end`、`compaction/prune`、`feedback/message-put`、`feedback/message-delete`、`feedback/record`、`goal/change`、`hook/invoked`、`hook/result`、`image/offload`、`llm/retry`、`llm/retry-started`、`plan/mode`、`schedule/change`、`subagent/catalog`、`subagent/model-selection-policy`、`team/member`、`team/message/delivered`、`team/mode`、`tool-workflow/run-start`、`tool-workflow/run-end`、`tool-workflow/agent-end`、`web/deepseek-search-llm-request`、`working-directory/change`、`workspace-root/change`、`workspace/changes`。

已知缺口（有内容，未采集）：

| 类型 | 缺什么 | 为什么没做 | 怎么补 |
|---|---|---|---|
| `compaction/summary` | 压缩摘要 | 未见过 | 出现样例后记为压缩条目 |
| `command/run`、`command/done` | 斜杠命令与输出 | 未见过，是否另有 `user/message` 未核实 | 核对后按命令输入采集或改为忽略 |
| `tool/ptc-dispatch`、`tool/ptc-dispatch-start` | 代码模式里嵌套的工具调用与结果 | 未见过 | 出现样例后按工具条目采集 |
| `subagent/descriptor`、`tool-workflow/agent-start` | 子 agent 与本会话的关系 | 未见过 | 出现样例后补父会话 |
| `team/message/queued`、`team/task` | 团队消息与任务 | 未见过，收件方是否另有副本未核实 | 核对后补采或改为忽略 |
| `todo/write`、`deliverables/presented` | 待办清单、交付文件清单 | 未见过，是否与工具参数重复未核实 | 核对后补采或改为忽略 |
| `action-cards/decision` | 用户在操作卡片上的选择 | 未见过 | 出现样例后再定 |

## 采集覆盖

- 格式里没有：`session.branch`、`session.repo`、`session.version`。
- 未采集 `session.parent`：`delegationDepth` 所见都是 0（见缺口表）。
- 未采集 `item.compaction`：未见过（见缺口表 `compaction/summary`）。
- 未采集 `attachment.document`、`attachment.file`：本机文件只以正文 `@"<路径>"` 出现，与手写提及分不开。
