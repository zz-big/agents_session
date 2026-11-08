# F: Claude Code provider

**Implement** `provider.Provider` in `internal/provider/claudecode` (constructor `New(home)`; register it in `provider/all` once implemented). Remove the `errNotImplemented` stub and its TODOs.

**Read:** `AGENTS.md`, `internal/provider/provider.go`, `providertest`, `docs/provider.md` (Claude Code section), `docs/data-model.md`, and the Codex provider as the reference for structure, cursor and tests.

**Integration paths:** this task also updates `internal/provider/all/all.go`, `Makefile`, `scripts/claude-audit.py`, `internal/app/app_test.go`, and its report. Public interfaces and shared contract suites stay frozen.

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
- **Session key:** main sessions use the file name (not `sessionId`, which a resumed conversation repeats in a new file; see `docs/provider.md`). Subagent records carry the parent's `sessionId`; their key is `<parent-session>/agent-<agent-id>` from the file path, with `ParentID` set to that parent. The scope prevents repeated agent names under different parents from overwriting each other. No sidecar is needed for identity.
- **Records:** `user`, `assistant`, `system`, `custom-title`, and inline `attachment` with subtype `queued_command` can carry model data. Other record/attachment payloads remain opaque and ignored without a diagnostic. Preserve their common UUID/parentUuid/sidechain header and pass input ancestry through them without emitting model data; main-file sidechain records remain excluded. Verify the list on real data (the local install has about 20 types) and record new ones in `docs/provider.md`.
- **Queued input:** read `attachment.prompt` from the JSONL itself, never from external attachment files. Nested `isMeta` and `origin.kind` determine provenance: human is eligible; task-notification, peer and other explicit non-human origins are not. Legacy entries without origin use the same text/image and injected-envelope classification as user records; empty prompts never open turns. Distinguish empty text from an explicit injected envelope: image-only input and reminder-plus-image input remain eligible, but an image never overrides a notification/command-output classification. Use the record timestamp, falling back to the attachment timestamp; process deliveries in file order, never reorder previously emitted turns by timestamp.
- **Logical input identity:** share one input path for user records and queued deliveries. Match UUID/source_uuid, deliveryId/delivery_id, or promptId aliases; use byte offset only if all are absent. Repeated deliveries and user/attachment mirrors open one turn, even across a restart. Equal text with distinct identities stays distinct. Duplicate old inputs do not change the current turn. Conflicting aliases pointing to different turns produce a bad-input diagnostic without merging those turns.
- **Response ownership versus ancestry:** stored items/usage keep their first response (`message.id`) or assistant-record owner; tool results stay with their call. Independently propagate parentUuid input context through split response records, tool results and ignored queued notifications. A new response follows that context; a known response never moves because a queued input appeared between blocks. Without known ancestry use the current input; do not guess by tool completion order or timestamps.
- **Turns:** a turn starts at a real user input: a `user` record or eligible queued delivery whose content is a string or text/image blocks, and that is not tool output (`tool_result` blocks), not injected (meta records, command output, system reminders: find the marker fields on real data) and, in a main transcript, not a sidechain record. A standalone subagent transcript accepts its own sidechain inputs. It ends at the assistant record with `stop_reason == "end_turn"`; a new real input before that leaves the previous turn `interrupted` only if the records say so, otherwise `unknown`. A delayed explicit interruption resolves an open/unknown turn to interrupted with the event timestamp, without changing the current input or overwriting an established completed/error/interrupted end. `Turn.NativeID` = `promptId` if present, else nil. Model from `message.model`.
- **Items:** one assistant API response is split across records that share `message.id`, one content block each. Emit one item per content block (`text` → assistant message, `thinking` → reasoning, `tool_use` → tool call), in record order, never duplicated when the same block is repeated. Identify blocks by `message.id` + `apiBlockIndex` + local block position; older records use `uuid` + local position (byte offset fallback when UUID is absent). Equal text in distinct blocks stays distinct. `tool_result` blocks in `user` records → tool result items.
- **Tool calls:** `tool_use.id` is `NativeID`; the result is the `tool_result` with the same `tool_use_id`, linked with `ResultItemSeq` (results may arrive out of order or never). `OK` = not `is_error`; unknown if the result is missing.
- **Usage:** one row per `message.id` (`Key` = `message.id`). Every split record repeats `message.usage`; take the last record's value, never sum. Tokens: `input_tokens`, `output_tokens`, `cache_read_input_tokens`, `cache_creation_input_tokens`; missing stays nil. Cost stays nil.
- **Titles:** from `custom-title` records (last one wins) as `model.SessionTitle`, owned by the session source.
- **Repo and branch:** `gitBranch` from records; `cwd` from records. Claude Code records carry no remote URL: `Repo` and `RepoID` stay nil (unknown). Do not run git or read `.git` to fill them.
- **Cursor:** as in Codex: byte offset after the last complete line, a prefix hash, and the state needed to re-emit the open turn and any pending tool calls and split assistant responses completely, including logical-input aliases and the separate response-owner/input-context maps. Versioned encoding.
- `Diagnostic.Key` = byte offset of the bad line.
- Long lines: real lines exceed 1 MB; no default `bufio.Scanner`.

## Acceptance

- `providertest.RunFile` passes on every case, including "agent files are only read"; `FuzzCursor` has a `FuzzXxx` entry, including a queued-input case.
- `archtest` passes with no new exceptions.
- Redacted fixtures (`AGENTS.md` rules) cover: multi-turn session; an assistant response split over several records with repeated usage; parallel tool calls with results in reverse order; a failed tool call; a call whose result never arrives; thinking blocks; a meta / injected user record; a subagent session with its parent; a `custom-title` record renamed twice; ignored record types; malformed line; trailing partial line; a line over 1 MB (generated in the test).
- Hand-written semantic assertions, independent of golden files, with values counted from the fixtures:
  - turn count and `End` per turn;
  - user items are exactly the real prompts; tool results and injected records never become user items or open turns;
  - one usage row per `message.id`, and the session's total output tokens;
  - each tool call's `ResultItemSeq` / `OK` point to its own result, including the reversed and pending cases;
  - the subagent session has `ParentID`; the title is the last `custom-title`.
- Queued fixtures and hand-written assertions cover mid-response delivery; a delayed old response followed by a new one; delayed/duplicate tool results followed by a new response; user/attachment mirrors in both orders; repeated delivery and source IDs; same text with distinct identities; nested meta, peer, notification, unknown-origin, empty and legacy deliveries; conflicting aliases; main/child sidechain rules.
- The app integration test appends an incomplete queued line, completes it while watching, restarts between delivery and mirrors/results, and restarts again without changes. Assert exact turn/item counts, response and result ownership, usage totals and no duplicates.
- Regression fixtures cover ancestry through opaque attachments/unknown types/system/control records, delayed interruption of an unknown prior turn (also across SQLite restart), preservation of an already completed end, and injected text with images versus legitimate image input.
- One golden file per fixture case; generated large-text tests use direct assertions rather than megabyte golden copies.
- `internal/app` verifies both agents together and a SQLite restart in the middle of a split response with pending tools, checking final usage, links and no duplicates.
- Manual, recorded in the report: `make dev-real-capture` then `make dev-real-status` on the real home, with source count, errors (must be 0), sessions, capture time and database size; independent checks of last-per-response tokens, ordered real-input digests, and response ownership derived from raw parent chains; report unresolved ancestry separately; and `make dev-real-claude-audit MODE=before` / `MODE=verify` around capture: compare recursive mode/size/mtime snapshots and transcript content hashes without reading settings or external attachment files. Report any concurrent agent changes separately.
- Extend `make dev-seed` with the Claude Code fixtures so `make stack-test` covers both agents.

**Out of scope:** cost, resume, OpenCode, Claude Code's `history.jsonl`, desktop or web conversations.

## Report

See `F-report.md` for test mapping, real-data verification, and remaining verification limits. Inline queued prompts are supported; other attachments remain out of scope.
