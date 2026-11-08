# F: Claude Code provider

**Implement** `provider.Provider` in `internal/provider/claudecode` (constructor `New(home)`, already registered in `provider/all`). Remove the `errNotImplemented` stub and its TODOs.

**Read:** `AGENTS.md`, `internal/provider/provider.go`, `providertest`, `docs/provider.md` (Claude Code section), `docs/data-model.md`, and the Codex provider as the reference for structure, cursor and tests.

## Read-only, without exception

Claude Code's files and settings belong to the user and to Claude Code.

- Open files only with `os.Open`; list directories with `os.ReadDir` / `filepath.WalkDir`. Never write, create, delete, rename, `chmod`, `chown` or touch anything under `~/.claude`, including `settings.json`, `CLAUDE.md`, `plugins/`, `sessions/`, `file-history/`, `shell-snapshots/`.
- Never run `claude` or any other program (no `os/exec`): `Detect` reads the version from session records, not from the CLI. No network.
- Read only what the model needs: session files and their per-session metadata under `projects/`. Do not read `tool-results/` attachments, `file-history/`, `backups/`, `telemetry/`, `memory/` or settings.
- These are enforced: `archtest` `TestAgentDataIsReadOnly` (static: allowed `os` calls, forbidden imports and calls) and the `providertest.RunFile` case "agent files are only read" (runtime: the whole home is made read-only and must be unchanged afterwards). Do not add exceptions to either; if you think you need one, stop and say why.
- Real data is read only through `make dev-real-*` (database under `.local/dev/data-real/`). Never point a test at the real home.

## Decisions for this task

- Port parsing logic from agentsview `internal/parser/claude*.go`; do not import it. Keep its notice and add a row to `THIRD_PARTY_NOTICES.md`.
- **Sources:** `projects/<dir>/<session>.jsonl` (main sessions) and `projects/<dir>/<session>/subagents/agent-<id>.jsonl` (subagents), append-only. Watch `projects/`. Per-session sidecar files (`<session>/custom-title.json`, `subagents/*.meta.json`) are read only if a field the model needs exists nowhere in the JSONL; check first.
- **Session key:** `sessionId`. A subagent file is its own session (`model.Session` per `docs/data-model.md`) with `ParentID` set to the main session; find where the parent and the agent's own id are recorded (file path, records, `.meta.json`) and write the rule into `docs/provider.md`.
- **Records:** only `user`, `assistant`, `system` and `custom-title` carry model data; every other `type` is ignored without a diagnostic. Verify the list on real data (the local install has about 20 types) and record new ones in `docs/provider.md`.
- **Turns:** a turn starts at a real user input: a `user` record whose content is a string or text/image blocks, and that is not tool output (`tool_result` blocks), not injected (meta records, command output, system reminders: find the marker fields on real data) and not a sidechain record. It ends at the assistant record with `stop_reason == "end_turn"`; a new real input before that leaves the previous turn `interrupted` only if the records say so, otherwise `unknown`. `Turn.NativeID` = `promptId` if present, else nil. Model from `message.model`.
- **Items:** one assistant API response is split across records that share `message.id`, one content block each. Emit one item per content block (`text` → assistant message, `thinking` → reasoning, `tool_use` → tool call), in record order, never duplicated when the same block is repeated. `tool_result` blocks in `user` records → tool result items.
- **Tool calls:** `tool_use.id` is `NativeID`; the result is the `tool_result` with the same `tool_use_id`, linked with `ResultItemSeq` (results may arrive out of order or never). `OK` = not `is_error`; unknown if the result is missing.
- **Usage:** one row per `message.id` (`Key` = `message.id`). Every split record repeats `message.usage`; take the last record's value, never sum. Tokens: `input_tokens`, `output_tokens`, `cache_read_input_tokens`, `cache_creation_input_tokens`; missing stays nil. Cost stays nil.
- **Titles:** from `custom-title` records (last one wins) as `model.SessionTitle`, owned by the session source.
- **Repo and branch:** `gitBranch` from records; `cwd` from records. Claude Code records carry no remote URL: `Repo` and `RepoID` stay nil (unknown). Do not run git or read `.git` to fill them.
- **Cursor:** as in Codex: byte offset after the last complete line, a prefix hash, and the state needed to re-emit the open turn and any pending tool calls and split assistant responses completely. Versioned encoding.
- `Diagnostic.Key` = byte offset of the bad line.
- Long lines: real lines exceed 1 MB; no default `bufio.Scanner`.

## Acceptance

- `providertest.RunFile` passes on every case, including "agent files are only read"; `FuzzCursor` has a `FuzzXxx` entry.
- `archtest` passes with no new exceptions.
- Redacted fixtures (`AGENTS.md` rules) cover: multi-turn session; an assistant response split over several records with repeated usage; parallel tool calls with results in reverse order; a failed tool call; a call whose result never arrives; thinking blocks; a meta / injected user record; a subagent session with its parent; a `custom-title` record renamed twice; ignored record types; malformed line; trailing partial line; a line over 1 MB (generated in the test).
- Hand-written semantic assertions, independent of golden files, with values counted from the fixtures:
  - turn count and `End` per turn;
  - user items are exactly the real prompts; tool results and injected records never become user items or open turns;
  - one usage row per `message.id`, and the session's total output tokens;
  - each tool call's `ResultItemSeq` / `OK` point to its own result, including the reversed and pending cases;
  - the subagent session has `ParentID`; the title is the last `custom-title`.
- One golden file per case.
- Manual, recorded in the report: `make dev-real-capture` then `make dev-real-status` on the real home, with source count, errors (must be 0), sessions, capture time and database size; a check that usage per session matches a count taken independently from the files (as was done for Codex); and `ls -la ~/.claude` modification times compared before and after, showing nothing changed.
- Extend `make dev-seed` with the Claude Code fixtures so `make stack-test` covers both agents.

**Out of scope:** cost, resume, OpenCode, Claude Code's `history.jsonl`, desktop or web conversations.
