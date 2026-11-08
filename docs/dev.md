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
| `make dev-seed` | 用 Codex 测试样例生成假主目录 |
| `make dev-capture` / `dev-watch` | 无界面采集一遍后退出 / 持续监听 |
| `make dev-status` / `dev-sessions` | 来源、会话、错误、诊断数量 / 最近的会话 |
| `make dev-search Q="..." [FIELDS=user_input,tool]` | 搜索 |
| `make dev-app` | 用假数据启动桌面应用 |
| `make dev-real-capture` / `dev-real-status` / `dev-real-search Q="..."` | 同上，读真实数据 |
| `make dev-reset` | 清空 `.local/dev` 下的假主目录和两个库 |
| `make stack-test` | 全链路：生成假数据 → 真实组件采集 → 查询 → 检查第二个写入进程被拒绝 |

`asx-dev` 是开发工具，不随产品发布；产品里的命令行 `asx` 仍然只读。
