# Step 1

**Goal:** when the app starts, it discovers Codex sessions (live and compressed) and captures them incrementally into the local database. Capture can be paused, resumed and stopped safely; after a restart it continues from the last committed position with no loss and no duplication.

Covers plan tasks 2, 3 and 6 (`docs/plan-m0-m1.md`) plus their integration.

| Task | Owns | Depends on |
|---|---|---|
| [A](A-store-sqlite.md) store | `internal/store/sqlite/` | - |
| [B](B-provider-codex.md) Codex provider | `internal/provider/codex/` | - |
| [C](C-fswatch-fsevents.md) watcher | `internal/fswatch/` | - |
| [D](D-capture-engine.md) engine | `internal/capture/`, `internal/testkit/` | - |
| [E](E-integration.md) integration | `internal/app/` | A, B, C, D |

**Shared paths**
- `go.mod`, `go.sum`, `THIRD_PARTY_NOTICES.md`, the dependency table in `docs/architecture.md`: any task may add entries; do not edit others' entries.
- Contract suites and interfaces (`internal/store/storetest/`, `internal/provider/providertest/`, `internal/memstore/`, `internal/model/`, `internal/provider/provider.go`, `internal/store/store.go`, `internal/archtest/`): frozen. If one must change, stop and propose the change with a reason; it lands first, then implementation continues.
- Only D edits `internal/testkit/`; others ask D.
- E does not edit A-D's packages. A bug found by E is handed to the owning task as a failing test in `internal/app/`; the owner fixes it in its package.

Each task runs on its own branch, follows `AGENTS.md`, and touches only what it owns.

**Done when**
- every automated acceptance item maps to a named test that exists and passes, and every manual check is recorded with steps and result;
- `make all` passes;
- the report uses this format:

```
| Acceptance item | Test name or manual steps | Result |
|---|---|---|
| Restart resumes from cursor | TestRestartResumes | pass |
| Quit from menu bar exits | open app, Quit, check process list | not verified |

Commands run: ...
Interface changes: ... (none, or what and why)
Open issues: ...
```

# Step 2

**Goal:** capture Claude Code sessions with the same guarantees as Codex. Plan task 4.

| Task | Owns | Depends on |
|---|---|---|
| [F](F-provider-claudecode.md) Claude Code provider | `internal/provider/claudecode/`, Claude section of `docs/provider.md`, and the integration paths listed in F | Step 1 |

Shared paths, frozen contracts and the report format are as in Step 1.

F 的实现与验收记录见 [F-report.md](F-report.md)，其中记录了排队输入的轮次归属、去重规则及验收边界。

# Step 3

**Goal:** measure a full cold backfill of all local Codex and Claude Code history. Plan task 7. OpenCode is deferred.

Report: [G-backfill-report.md](G-backfill-report.md).

# Step 4

**Goal:** a read-only `asx` CLI over the local database: list, search, show, stats, export, status, doctor. Plan task 13.

| Task | Owns | Depends on |
|---|---|---|
| [H](H-cli.md) CLI | `cmd/asx/`, the paths listed in H | Step 2 |

Shared paths, frozen contracts and the report format are as in Step 1.

H 的实现与验收记录见 [H-report.md](H-report.md)。

# Step 5

**Goal:** any agent can read earlier sessions of any agent through `asx read` (M2 step 1, [client.md](../client.md)).

| Task | Owns | Depends on |
|---|---|---|
| [I](I-read.md) session reading | `cmd/asx/` read command, `internal/readview/`, `internal/redact/`, the interface changes listed in I | Step 4 |

Shared paths, frozen contracts and the report format are as in Step 1.

I 的实现与验收记录见 [I-report.md](I-report.md)。恢复命令已移出 I，作为后续独立任务。


# Step 6

**Goal:** deliver a local desktop reading workflow over the existing backend: browse sessions, read the timeline, search and navigate to a hit, and inspect capture state. Follow the approved component direction, scheme A.

| Task | Owns | Depends on | Status |
|---|---|---|---|
| [J](J-desktop-ui.md) desktop Web UI | `frontend/`, `i18n/`, desktop adapters and build paths explicitly listed in J | H, I | J0 core/scaffold implemented; real binding pending review |

The page and interaction design lives in [desktop-ui.md](../desktop-ui.md). File-change facts, resume commands, MCP and sync remain independent future tasks; they are not prerequisites for the first desktop UI delivery.

J 第一批实现、验收和未完成项见 [J-report.md](J-report.md)；下一步读取边界见 [J-read-boundary-review.md](J-read-boundary-review.md)，尚未实施。

新增产品前置：[J-P 先选项目再采集](J-project-capture-review.md)。用户要求实施后已接通候选发现、范围保存与引擎限制，验收见 [J-P-report.md](J-P-report.md)。完整 J1 项目内分页及独立 DesktopRead facade 仍未交付。
