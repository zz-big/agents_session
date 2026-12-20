# Kimi

续读 Kimi 桌面版内嵌 Kimi Code 的事件记录；核实于桌面版 3.2.31–3.2.33（协议 1.4 至 `1.5`）。独立的 Kimi Code CLI 未核实，不读。

## 来源与身份

- 桌面数据根在 macOS 为 `~/Library/Application Support/kimi-desktop`，在 Windows 为默认用户目录下的 `AppData/Roaming/kimi-desktop`（[Daimon 的 Windows 路径](https://github.com/MoonshotAI/kimi-code/issues/1118)），在 Linux 按 Electron 惯例取 `~/.config/kimi-desktop`（未核实：没有 Linux 版的实际数据，核实办法是在 Linux 桌面版上确认该目录）。会话相对数据根位于 `daimon-share/daimon/runtime/kimi-code/home/sessions/<项目>/<会话ID>/`，键取目录名（`conv-…`）。重定向到默认用户目录之外的 AppData 尚未支持，需要由 provider 接收重定位后的根。
- `agents/main/wire.jsonl` 是对话（`Incremental`）；`state.json` 是状态与标题（`Annotation`）。
- 工作目录取 `state.json` 的 `workDir`（旧格式 `cwd`）。
- 标题：`isCustomTitle` 为真用 `title`，否则用同项目 `ctitle-…` 标题运行生成的文字；标题运行计入对话单元的指纹与路由。

## 解析要点

- 轮次原生 ID 取循环事件里的字符串 `turnId`，不取顶层的整数计数。
- 去掉桌面版注入的开头 `<meta …/>` 与 `<attachment>{…}</attachment>`；后者是用户附件，排队副本按路径读，其余记引用。
- 轮次结束以 `turn.ended` 为准：`cancelled` 记为中断，`failed` 与 `blocked`（被 hook 拦下）记为出错；`step.end` 只有 `end_turn` 结束轮次。
- `origin.kind` 是定时任务、后台任务、hook、注入、重试等自动来源的输入不是用户输入：`turn.prompt` 只开轮次，`turn.steer` 跳过。
- 工具结果只在调用所在轮次配对；`kimi-file://<id>` 图片读会话 `media/`。

## 格式依据

Kimi Code 开源，类型与枚举值对照 `3a2ae9da`（协议 1.5）。桌面版内嵌的版本没有标出对应提交，以协议版本为准。

- 全部落盘类型：[wire-manifest.d.ts](https://github.com/MoonshotAI/kimi-code/blob/3a2ae9da1df6203f3ba2bf97757b7f82df638786/packages/agent-core-v2/docs/wire-manifest.d.ts)。
- 结束原因：[turnOps.ts](https://github.com/MoonshotAI/kimi-code/blob/3a2ae9da1df6203f3ba2bf97757b7f82df638786/packages/agent-core-v2/src/agent/loop/turnOps.ts)、[journal.ts](https://github.com/MoonshotAI/kimi-code/blob/3a2ae9da1df6203f3ba2bf97757b7f82df638786/packages/agent-core-v2/src/agent/loop/journal.ts)；输入来源：[types.ts](https://github.com/MoonshotAI/kimi-code/blob/3a2ae9da1df6203f3ba2bf97757b7f82df638786/packages/agent-core-v2/src/agent/contextMemory/types.ts)。

## 记录目录

- 处理：`turn.prompt`、`turn.steer`、`turn.cancel`、`turn.ended`、`llm.request` 与四种循环事件。
- 忽略副本：`context.append_message`（发给模型的上下文）、`usage.record`、`prompt.completed`、`prompt.aborted`。
- 忽略不含正文的：`context.append_loop_event/step.begin`、`metadata`、`config.update`、`permission.set_mode`、`tools.register_user_tool`、`tools.set_active_tools`、`tools.update_store`、`tools.settled`、`tool_select.initialized`、`tool_select.tools_changed`、`file_history.checkpoint`、`file_history.tracked`、`llm.tools_snapshot`、`changeNotifier.snapshot`、`profile.bind`、`environment.set_binding`、`token_counting.measured`、`token_counting.turn_recorded`、`daimon.conversation.inlineUi.versions`。
- 忽略源码里有、未见过的状态：`full_compaction.begin`、`full_compaction.cancel`、`full_compaction.complete`、`cron.add`、`cron.cursor`、`cron.delete`、`goal.create`、`goal.update`、`goal.clear`、`interruptionReminder.recorded`、`interruptionReminder.requested`、`mcp.server_failed`、`mcp.server_failure_resolved`、`mcp.tools_discovered`、`permission.record_approval_result`、`plan_mode.enter`、`plan_mode.cancel`、`plan_mode.exit`、`plugin.session_start`、`swarm_mode.enter`、`swarm_mode.exit`、`tower_mode.enter`、`tower_mode.exit`、`tools.reset_active_tools`、`tools.unregister_user_tool`。

已知缺口（有内容，未采集）：

| 类型 | 缺什么 | 为什么没做 | 怎么补 |
|---|---|---|---|
| `context.apply_compaction` | 压缩摘要 | 未见过 | 出现样例后记为压缩条目 |
| `context.undo`、`context.clear` | 撤销与清空：被撤销的轮次仍会显示 | 未见过 | 出现样例后标记或移除被撤销的轮次 |
| `forked` | 分叉来源 | 记录里没有父会话 ID，未见过 | 出现样例后找到父会话，并避免重复采集副本 |
| `subagent.spawned`、`subagent.started`、`subagent.completed`、`subagent.failed`、`subagent.cancelled` | 子 agent 的归属与结果摘要 | 未见过；子 agent 的记录文件也不读 | 出现样例后把各子 agent 作为子会话采集 |
| `task.started`、`task.terminated` | 后台任务的状态与输出 | 未见过，与工具结果的关系未核实 | 出现样例后核对是否另有副本 |
| `interaction.request`、`interaction.resolved` | 审批与提问的内容和回答 | 未见过，回答是否也在工具结果里未核实 | 核对后补采或改为忽略 |
| `prompt.steered` | 中途补充的输入 | 未见过，是否总有对应的 `turn.steer` 未核实 | 核对后补采或改为忽略 |
| `plan.revision` | 计划正文：记录里只有文件摘要 | 未见过 | 出现样例后按摘要读取计划文件 |

图片、音频、视频输入的内容块不登记，出现即报 `unknown_record`。

## 采集覆盖

- 格式里没有：`session.branch`、`session.repo`、`session.version`。
- 未采集 `session.parent`：未见过子 agent（见缺口表）。
- 未采集 `item.compaction`：未见过压缩事件（见缺口表）。
- 未采集 `tool.duration`：耗时语义未核实。
