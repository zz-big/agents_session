# B: Codex provider

**Implement** `provider.Provider` in `internal/provider/codex` (constructor `New(home)`, already registered).

**Read:** `internal/provider/provider.go`, `providertest`, `docs/provider.md` (Codex section: files, record types, the two item streams, usage records), `docs/data-model.md`.

**Decisions for this task**
- Port parsing logic from agentsview `internal/parser/codex*.go`; do not import it.
- Sources: `sessions/**/rollout-*.jsonl` (live, append-only), `sessions/**/rollout-*.jsonl.zst` and `archived_sessions/*.jsonl.zst` (compressed, immutable). Watch `sessions/` and `archived_sessions/`.
- Decompress with `github.com/klauspost/compress/zstd` (BSD-3-Clause, pinned). A compressed source uses the same cursor as a plain one, over the decompressed bytes.
- Session key: `session_meta.id`, so a session that moves from `.jsonl` to `.jsonl.zst` keeps its keys and is overwritten, not duplicated. `ParentID` from `source.subagent.thread_spawn.parent_thread_id`.
- Turns: `task_started` opens, `task_complete` completes, `turn_aborted` ends as `interrupted`; `Turn.NativeID` = `turn_id`. Model from `turn_context.model`.
- Items come from `item_completed` only; `response_item` is not an item source (its `role=user` messages include injected context). If something needed exists only in `response_item` (for example encrypted reasoning size), take that field from it without emitting a second item.
- Tool calls: tool-like completed items (`CommandExecution`, `McpToolCall`, `FileChange`, ...) produce a call item and a result item linked through `ToolCall.ResultItemSeq`; `NativeID` = the call ID the record carries. Verify the fields on real data first.
- Usage: first check on a session that has both whether `token_usage_record` and `token_count` describe the same responses. Pick one rule that never counts a response twice, write it into the Codex section of `docs/provider.md`, then implement it. `Key` = `response_id` where available, else the record's `ordinal`.
- Cursor: byte offset after the last complete line (of decompressed data for `.zst`), a prefix check (hash of the first min(4096, consumed) bytes), and the state needed to re-emit the open turn completely, including tool calls waiting for results. Versioned encoding.
- `Diagnostic.Key` = byte offset of the bad line. Cost stays nil.

**Acceptance**
- `providertest.RunFile` passes on every plain `.jsonl` case, and `FuzzCursor` has a `FuzzXxx` entry.
- Every case also parsed as `.jsonl.zst` gives the same snapshot; the same session present first as `.jsonl` and then as `.jsonl.zst` yields one session, no duplicate turns or items.
- Redacted fixture cases cover: multi-turn session, aborted turn, injected context in `response_item` user messages, tool calls with success and failure, two parallel calls whose results arrive in reverse order, a call whose result has not arrived, encrypted reasoning, context compaction, subagent session, a session with `token_usage_record` and one with only `token_count`, malformed line, trailing partial line, a line over 1MB (real lines reach about 2.1MB; no default `bufio.Scanner`), and one old (0.118) plus one recent (0.16x) CLI version.
- Semantic assertions written by hand, independent of golden files, with values counted from the fixtures:
  - turn count and `End` per turn (`turn_aborted` is `interrupted`);
  - user items are exactly the real prompts; injected context never becomes a user item;
  - usage rows per response with no double counting; total output tokens of the session;
  - each tool call's `ResultItemSeq` / `OK` point to its own result, including the reversed and pending cases;
  - subagent session has `ParentID` set;
  - assistant text present.
- One golden file per case. Golden files only confirm stability; they never replace the assertions above.

**Out of scope:** resume, cost, other agents.
