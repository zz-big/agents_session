# 采集

`internal/capture` 把 provider 的输出写进派生库 `~/.asx/asx.db`；默认值以 `internal/config` 为准。

## 项目范围

只采用户选中的文件夹下的会话；选择存在 DataDir 的 `projects.json`。

- 没选就不采集，不退回全量；设置损坏直接报错。
- 会话工作目录等于或在所选目录之下（按路径段比较）才属于它；归属未知的不采。
- 路径按各自格式进行词法规整：POSIX 保留 `/`；Windows 盘符路径写成 `C:/work/project`，UNC 路径写成 `\\server\share/project`（共享根保留反斜杠，其后用 `/`），扩展长度路径规整为对应的盘符或 UNC 路径。只有盘符、反斜杠开头的共享根或 `\\?\` 前缀算 Windows 路径：以 `//` 开头的路径按 POSIX 处理（bash 里 `cd //path` 会留下这种 cwd，它等同 `/path`），所以共享根不能用正斜杠写；POSIX 路径比较区分大小写，Windows 路径不区分（与 NTFS 默认一致，用户在 cmd 里敲的大小写不影响归属；目录单独开启区分大小写的少见情况会被并成一个）；跨盘符或共享根不能相互覆盖。
- 选中后补采历史再增量；取消只停未来采集，保留已有数据。
- 归属发现只读判定所需的字节，有上限；无法确认、超限或冲突就报告，不猜。

范围栅栏 `Scope`（`capture.New` 必须传入）：

| 方法 | 约定 |
|---|---|
| `Observe` | 看到全部单元，指纹变了才重新 `Identify`；归属未知与来源损坏的结论同样缓存，暂时读不了的（`projects.ErrUnidentified`）下次再读 |
| `Admit` | 范围外返回 `projects.ErrExcluded`，不解析也不记错误 |
| `Commit` | 在读锁下按当前选择复查，仍在范围内才写；否则丢弃，不推进 cursor |
| `Generation` | 选择变化时递增，触发重读 `Annotation` 单元 |

- 确认新选择会等在途提交结束，之后旧授权不能再写。
- `TestSelectionWaitsForAnActiveCommitAndExcludesLaterCommits` 是唯一靠时间的并发断言：Go 不靠时间观察不到 goroutine 阻塞在锁上，为此加测试专用等待点不值得。

## 何时解析

| 触发 | 规则 |
|---|---|
| 对账 | 启动、定时、唤醒后、监听溢出或 `Rescan` 时；单元没有状态、指纹或解析器版本变了、有错误、或 `Generation` 变了就解析 |
| 文件事件 | 按单元去抖；持续变化的最迟 4 个去抖周期后入队 |
| 活跃轮询 | 30 分钟内修改过的来源每个去抖周期 `Stat` 一次，补充系统文件事件（macOS 在文件关闭时报内容变化）；停顿超过窗口的要等事件或下次对账；`Stat` 失败只记一次错误，继续轮询 |
| 提前重试 | 检测、清点或归属暂时读不了时提前对账：间隔从一个去抖周期起翻倍，最长为对账周期，对账中不再出现就归零；清点失败的 agent 沿用上次的监听目录 |

## 怎么解析

| 模式 | 写入 |
|---|---|
| `Incremental` | 每批一个事务（数据 + cursor），`More` 就继续；只有读完的那批才保存指纹 |
| `Replace` | 一次 `Replace` |
| `Annotation` | 按范围过滤后 `Apply`，从不删除 |

- **批次校验**：行属于同一会话且工作目录一致、必采字段齐全（`model.Batch.Check`）、`Annotation` 只含标题与诊断；否则 `capture.ErrConflict`。
- **重置**：`Reset` 或解析器版本变化时删该来源数据重读；一轮内第二次 `Reset` 算损坏。
- **出错**：保留 cursor，不影响其他来源。损坏（`provider.ErrBroken`、`capture.ErrConflict`、panic）在指纹与解析器版本不变时不再重试；其余错误等下次对账或事件。
- **来源消失**（`fs.ErrNotExist`）或不再属于所选项目：保留数据，清掉它的错误；App 没运行时消失的在下次对账清。
- **调度**：同一来源不并发，总并发有上限，最近修改的优先；暂停后不启动新解析，退出时写完已产出的批次。
- **派生**：写入前推导 `RepoID`、填诊断时间，provider 保持确定性。

## 状态

- `Engine.Status` 是内存快照；`AgentStatus.Errors` 是该 agent 当前仍失败的来源数，加上本次对账的检测或清点错误；持久错误看 `SourceErrors`。
- `Engine.Changes` 是容量 1 的信号通道，只表示“再读一次 `Status`”。
- 库由 App 或 `asx capture` 写（写锁互斥），其他命令只读打开。
