# G：全量补齐实测报告

计划任务 7。本机全部 Codex 与 Claude Code 历史，从空库冷启动只读采集，记录耗时、库大小、CPU 与内存峰值，并据 Claude Code 身份查找的回溯距离决定 cursor 是否回收。OpenCode 暂缓，不在范围内。

## 环境与方法

- 机器：15 核、48 GB 内存的 macOS；默认配置（批次 4 MiB，并行解析 2）。
- 全部通过 `dev-real-*` 目标，`REAL_ENV` 只覆盖数据目录：`ASX_DATA_DIR=$(CURDIR)/.local/dev/data-real/backfill`（新目录，未复用旧库）。主目录为真实主目录，只读。
- 耗时与资源：`REAL_ENV` 末尾加 `/usr/bin/time -l` 包住 `asx-dev capture`；另用每秒一次的 `ps` 采样记录 RSS 与 CPU%（采样脚本在项目外临时目录，不入库）。
- 采集期间本会话的 Claude Code 一直在正常工作（编辑脚本、运行测试），它的会话文件也在被采集的数据之中。

## 结果

| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| 冷启动耗时 | `make dev-real-capture`（带 `time -l`） | 3m22.7s；CPU user 253s + sys 52s，平均约 1.5 核 |
| CPU 峰值 | 每秒采样 193 次 | 峰值 201%，p50 155%，p90 182%（满载为 1500%） |
| 内存峰值 | `time -l` 与采样 | 最大 RSS 82 MiB（采样峰值 76 MiB），峰值内存占用 72 MiB |
| 库大小与状态 | `make dev-real-status` | 3,194 来源（Codex 3,176、Claude Code 18），2,515 会话，来源错误 0，诊断 0；库 1,703,686,144 字节 |
| cursor 大小 | 同上 | 合计 37,012,849 字节，最大 3,084,363 字节（Claude Code 长会话） |
| 无变化重启 | 再次 `make dev-real-capture` | 0.85s，最大 RSS 44 MiB |
| Claude Code 用量、输入、归属 | 采集后立即 `make dev-real-claude-audit MODE=verify` | 18 会话、12,319 条用量、785 条输入、12,169 条可解析归属全部一致；150 条父链不可解析，单列 |
| Claude Code 数据不变 | 同上，与 `MODE=before` 快照比较 | 1 个会话文件、4 个路径有变化，即本会话自身的写入（见下） |
| 补齐期间 agent 无感 | 本会话在采集期间持续使用 | 未觉察卡顿；仅为主观观察，没有测 agent 侧延迟 |

第一次 verify 在采集结束几分钟后运行，报 1 个会话用量、2 条归属不一致：是采集之后本会话又写入的记录。为此 verify 现在把“库最后提交之后才被写入的会话”单独计数（`sessions_written_after_capture`），不计为不一致；数据不变比较失败时只输出变化的路径数与会话文件数，不输出路径。紧接着再采集一次后 verify，上述计数全部为 0。

## cursor 回收决定：不回收

`make dev-real-claude-audit MODE=reach` 独立重放解析器的身份查找，统计被引用的轮次距最新输入多少轮：

| 查找 | 0 | 1 | 2 | 3–4 | 5–9 | 10–49 | 50+ |
|---|---|---|---|---|---|---|---|
| 记录（父链） | 48,158 | 0 | 0 | 0 | 33 | 684 | 0 |
| 响应 | 12,307 | 0 | 0 | 0 | 16 | 314 | 0 |
| 块 | 0 | 0 | 0 | 0 | 16 | 314 | 0 |
| 工具调用结果 | 15,244 | 41 | 2 | 0 | 9 | 163 | 0 |
| 输入别名 | 12,110 | 762 | 109 | 7 | 8 | 35 | 0 |

真实数据里有上千次查找回溯 10–49 轮（重复出现的旧响应及其块、很晚才返回的工具结果）。安全的保留窗口至少要 50 轮，而这些会话平均约 44 轮，按轮次回收几乎省不下空间，却会让这些迟到记录重复或丢失关联。因此保留现状：cursor 约为文件大小的 3%，最大 3 MiB，无变化重启 0.85s。若以后单个会话的 cursor 成为瓶颈，再考虑按块哈希等内容压缩，而不是按轮次丢弃。

## 未验证

- Codex 的数据正确性本次未独立复核（Codex 的独立核对见任务 B），只看了来源错误为 0、诊断为 0。
- Codex 文件采集前后是否不变没有做快照比较；只读由 `archtest` 与 `providertest.RunFile` 在代码层保证。
- 没有测 agent 侧响应延迟；没有测磁盘冷缓存下的耗时（本次文件多在页缓存中，`time -l` 报块读取 0）。
- 长时间实时监听下的内存走势未测。

## Commands run

```bash
make dev-real-claude-audit MODE=before   # REAL_ENV="ASX_DATA_DIR=.../backfill"
make dev-real-capture                    # REAL_ENV="ASX_DATA_DIR=.../backfill /usr/bin/time -l"
make dev-real-status
make dev-real-claude-audit MODE=verify
make dev-real-capture                    # 无变化重启
make dev-real-claude-audit MODE=reach
make all
```

Interface changes: none。`scripts/claude-audit.py` 新增 `MODE=reach`，verify 增加采集后写入的会话计数与变化计数。
