# E: Integration

**Prove** the step 1 goal with real components through `app.New(cfg)`, using a temp `Home` and `DataDir` and short durations. E does not edit other tasks' packages: hand a bug to its owner as a failing test here.

**Read:** `docs/tasks/README.md` (goal), `docs/capture.md`.

**Scenarios (tests in `internal/app`)**
1. First capture of a main session and a subagent file (task B fixtures), including the parent link.
2. Live append (watcher only): with `ReconcileInterval` set far beyond the test duration, appended complete lines appear within seconds, so only FSEvents can have delivered them; completing a partial line later adds it.
3. Process restart: Stop, append while stopped, then a **new** `Core` on the same `DataDir`: only new lines parsed, no duplicates.
4. Interrupted backfill: Stop mid-backfill with a small `MaxBatchBytes`, then a new `Core`: fully captured, no duplicates.
5. Truncate and rewrite a file: old rows gone, new content captured.
6. Delete a session file: data stays.
7. Within one `Core`: changes made while paused appear only after Resume.
8. Stop returns after the in-flight batch commits; the database then opens ReadOnly.
9. A malformed line appears once in diagnostics, also after a restart.
10. Crash recovery (`TestCrashRecovery`): re-run the test binary as a child process (temp `Home`, `DataDir`, real SQLite, small `MaxBatchBytes`, a fixture that needs many batches). The child wires the real provider, watcher and engine around `testkit.NewStore(sqlite)` with `SetParkAfter(1)`, waits on `Gate.AwaitArrival`, then prints `ready` and blocks; this test-only wiring adds nothing to product code. On `ready`, the parent opens the database read-only, confirms at least one batch is committed and the source is not drained, kills the child with SIGKILL (`Stop()` is never called), waits for it to exit, and confirms again that the source is not drained. A new `app.New` `Core` on the same `DataDir` then finishes capture; its result equals a clean single run over the same files (`storetest.Dump` snapshot and final source cursor), with no duplicates. Rollback of a transaction interrupted mid-write stays in task A's tests.
11. Compression: a live `.jsonl` session replaced by its `.jsonl.zst` (as Codex does) leaves one session with no duplicate turns or items.

Also start `bin/asx-app` by hand: menu bar icon appears, closing the window hides it, Quit exits. Report what was and was not verified.
