# Kimi

续读 Kimi 桌面版内嵌 Kimi Code 的事件记录；核实于桌面版 3.2.31（协议 1.4、1.5）。独立的 Kimi Code CLI 未核实，不读。

## 来源与身份

- 会话目录 `~/Library/Application Support/kimi-desktop/daimon-share/daimon/runtime/kimi-code/home/sessions/<项目>/<会话ID>/`，键取目录名（`conv-…`）。
- `agents/main/wire.jsonl` 是对话（`Incremental`）；`state.json` 是状态与标题（`Annotation`）。
- 工作目录取 `state.json` 的 `workDir`（旧格式 `cwd`）。
- 标题：`isCustomTitle` 为真用 `title`，否则用同项目 `ctitle-…` 标题运行生成的文字；标题运行计入对话单元的指纹与路由。

## 解析要点

- 轮次原生 ID 取循环事件里的字符串 `turnId`，不取顶层的整数计数。
- 去掉桌面版注入的开头 `<meta …/>` 与 `<attachment>{…}</attachment>`；后者是用户附件，排队副本按路径读，其余记引用。
- 工具结果只在调用所在轮次配对；`kimi-file://<id>` 图片读会话 `media/`。

## 记录目录

- 处理：`turn.prompt`、`turn.steer`、`turn.cancel`、`turn.ended`、`llm.request` 与四种循环事件。
- 忽略副本：`context.append_message`（发给模型的上下文）、`usage.record`、`prompt.completed`。
- 忽略不含正文的：`context.append_loop_event/step.begin`、`metadata`、`config.update`、`permission.set_mode`、`tools.register_user_tool`、`tools.set_active_tools`、`tools.update_store`、`tools.settled`、`tool_select.initialized`、`llm.tools_snapshot`、`changeNotifier.snapshot`、`profile.bind`、`environment.set_binding`、`token_counting.measured`、`token_counting.turn_recorded`、`daimon.conversation.inlineUi.versions`。

## 采集覆盖

- 格式里没有：`session.branch`、`session.repo`、`session.version`。
- 未采集 `session.parent`：未见过子 agent。
- 未采集 `turn.error`：只见过完成与取消。
- 未采集 `item.compaction`：未见过压缩事件。
- 未采集 `tool.duration`：耗时语义未核实。
