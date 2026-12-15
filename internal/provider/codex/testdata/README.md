# Codex fixtures

这些短样例依据本机 Codex CLI 0.118 与 0.16x 的 JSONL 字段结构整理；所有会话、响应、轮次、调用 ID、路径、模型名、仓库、用户输入与输出均替换为固定假值。保留实际的事件类型、嵌套结构和两种用量流的相对顺序，不包含真实提示、工具参数、凭据或加密数据。

- `recent.jsonl`：两轮、注入上下文、推理元数据、工具成败、压缩上下文、两种用量流、坏行及尾部半行。
- `old.jsonl`：旧版仅 `token_count` 的用量流及重复通知。
- `subagent.jsonl`：子会话的父 ID。
- `diverge.jsonl`：两套用量流在 `token_count` 漏报一次响应后不再一致；前一轮的工具条目在下一轮开始后才完成；结尾一条轮次 ID 对不上的结束事件。对应本机真实数据上发现的两个缺陷。
- `gap.jsonl`：只有 `token_count` 的会话：继承的起始累计值、重复通知、某次响应没有自己的事件（累计值多涨）、累计值重置。
- `session_index.jsonl`：标题来源，同一会话以最后一行为准，含坏行与空 ID。
- `header.jsonl`：自己的元数据在前、复制的父元数据在后（本机分叉文件的实际顺序），秒级轮次时间、毫秒级条目时间，以及缺失 / null / 数值 0 的用量区别。

并行工具反序结果、未完成工具与坏行是基于相同字段结构编排的边界场景；超大行由测试生成，避免提交大体积样例。`.zst` 从上述相同字节在测试内生成，验证解压后的解析结果完全一致。

Golden 文件首次建立，记录当前解析行为；语义正确性由 `TestSemanticsAndGolden` 的独立断言检查，不依赖 golden 自证。

- `late.jsonl`：两轮交叠、旧轮次 pending 调用反序完成、重复通知、迟到模型 / 结束 / 用量，以及迟到推理的加密长度。`late.golden.json` 与独立语义断言配合验证。
- `fork-parent.jsonl`、`fork-child.jsonl`、`resumed.jsonl`：同一会话 ID 出现在三个 rollout 文件中：父会话；分叉的子 agent 文件（自己的头部在前，复制的父头部与父轮次在后，不属于子会话；结尾一条没有开始记录的轮次只有用量）；恢复会话的新文件（头部仍是原会话 ID，带 `history_base`）。测试以文件名中的线程 ID 区分会话，确认没有文件覆盖另一个文件的条目。
- `outcomes.jsonl`：带耗时（`duration.secs` / `nanos`）的命令条目，以及带 `error` 的结束事件。按解析器读取的字段编排，用于证明 `tool.duration` 与 `turn.error` 的采集声明。
- `tools.jsonl`：`FileChange`、`WebSearch`、`CollabAgentToolCall` 三类工具条目（成功、失败与中断），`custom_tool_call_output` 与 `function_call_output` 里的工具输出图片，以及一条被目录忽略的流式事件。按解析器读取的字段编排，用于让记录目录中每个已处理类型都有样例。
- `images.jsonl`：图片活动。`exec` 内查看一张图片并挂上输出图片；图片生成成功（只取一份图片）与失败；一次查看两张、查看与生成混在一起时不挂查看的图片；查看条目与输出同 ID 时直接配对；未知的 `Extension` 报诊断；一次独立网页搜索（没有状态字段）；中断轮次留下的查看不会拿到下一轮的图片。字段结构依据本机 CLI 日志，失败与混合场景为编排。
