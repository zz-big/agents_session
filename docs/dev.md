# 本地开发

## 原则

- 开发环境自成一体：生成的数据、库都在项目的 `.local/dev/`（经 `.git/info/exclude` 忽略），编译产物在 `bin/`，不写项目以外的地方。
- 默认不碰真实数据：采集读的是由测试样例生成的假主目录。只有 `dev-real-*` 读真实 agent 数据，而且只读，库写在单独的 `.local/dev/data-real/`。
- 代码里没有"开发模式"：只有两个环境变量决定路径（见 `internal/config`），开发环境的取值只在 Makefile 里。
- 同一个数据目录同时只允许一个写入进程（App 或 `asx-dev capture`），第二个直接报错；进程崩溃时锁自动释放。

## 目录

```
.local/dev/home/        假的 agent 主目录（由 make dev-seed 生成）
.local/dev/data/        假数据的库
.local/dev/data-real/   真实数据（只读采集）的库
bin/                    asx-app、asx、asx-dev
```

## 命令

| 命令 | 作用 |
|---|---|
| `make dev-seed` | 用 Codex 与 Claude Code 测试样例生成假主目录 |
| `make dev-capture` / `dev-watch` | 无界面采集一遍后退出 / 持续监听 |
| `make dev-status` / `dev-sessions` | 来源、会话、错误、诊断数量 / 最近的会话 |
| `make dev-search Q="..." [FIELDS=user_input,tool]` | 搜索 |
| `make dev-app` | 用假数据启动桌面应用 |
| `make dev-real-capture` / `dev-real-status` / `dev-real-search Q="..."` | 同上，读真实数据 |
| `make dev-reset` | 清空 `.local/dev` 下的假主目录和两个库 |
| `make stack-test` | 全链路：生成假数据 → 真实组件采集 → 查询 → 检查第二个写入进程被拒绝 |

`asx-dev` 是开发工具，不随产品发布；产品里的命令行 `asx` 仍然只读。

Claude Code 的只读格式与用量核对：`make dev-real-claude-audit` 只输出聚合格式事实；采集前运行 `MODE=before`，采集后运行 `MODE=verify`。后者核对递归权限/大小/修改时间与会话内容哈希，并独立按响应 ID 取最后用量，与 SQLite 的四类 token 逐条比较；还按原生身份去重后核对有序用户输入摘要，并从每个响应首条记录的原始父链独立核对归属。无法解析的父链单独计数，不当作已验证。清单只保存哈希化路径，位置为 `.local/dev/data-real/claude-before.json`，不读取设置和附件正文。核对期间 agent 自身写入也会使前后对比失败。`MODE=reach` 只统计解析器身份查找（记录、响应、块、调用、输入）回溯到距最新输入多少轮之前，用于决定 cursor 中身份表的保留窗口。

需要冷启动验证 Claude 时，可在项目内创建只包含 `.claude` 只读访问别名的独立主目录，并通过 `REAL_ENV` 覆盖 `dev-real-*` 的 `ASX_AGENT_HOME` 和 `ASX_DATA_DIR`，将新库放在 `.local/dev/data-real/` 的独立子目录；不要删除或直接改写已有数据库的内部表来强制重采集。
