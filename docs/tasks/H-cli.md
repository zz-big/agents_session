# H: read-only CLI

**Implement** the `asx` commands in `cmd/asx` (plan task 13): `list`, `search`, `show`, `stats`, `export`, `status`, `doctor`. Every command is a short-lived process that opens the local database read-only through `service`; it works whether or not the app is running. Remove `notImplemented` and its TODO.

`list` is not in the plan's list; it is added because `show` and `export` need a session ID, and search is not the only way to find one.

**Read:** `AGENTS.md`, `docs/overview.md` (positioning: read-only, no network), `docs/app.md` (interaction rules: unknown is not 0), `docs/search.md`, `internal/service`, `internal/store/store.go` (queries, paging, stats), `internal/export`, `cmd/asx-dev` (existing paging loops to reuse as patterns).

**Owns:** `cmd/asx/`, its tests and testdata, a `dev-real-asx` Makefile target, `docs/dev.md` (CLI section), and the report `H-report.md`. Minimal additions allowed outside: one read-only detection function in `internal/app` for `doctor` (below), and adding `cmd/asx` to `readOnlyPackages` in `internal/archtest/readonly_test.go`. Store, service query types, model and contract suites stay frozen; if a command needs a new service method, stop and propose it.

## Read-only, no network

- The CLI writes nothing: no files (export goes to stdout; the user redirects), no database writes, no lock files. `archtest` enforces this once `cmd/asx` is in `readOnlyPackages`; add no exceptions.
- Never create the database: with no database at `DBPath`, print where it was expected and that the app creates it, exit 1, and leave the data directory unchanged (tested).
- Never touch `asx.lock`. Probing the app's flock could make a starting app fail, so `status` does not report whether the app is running.
- `doctor` detects agents through each provider's `Detect` (reads recorded versions, never runs agent programs). No network.
- Tests use fixture homes and temporary data directories only. Real data only through `make dev-real-asx`, which sets `ASX_DATA_DIR` to a `.local/dev/data-real/` database and passes `ARGS`.

## Decisions for this task

- **Structure:** `main` only parses `os.Args` and exits; the commands run through a `run(ctx, args, stdout, stderr, deps) int` so tests call it in-process. One file per concept (flags/filters, output formatting, each command group); keep flag parsing in one place.
- **Exit codes:** 0 success, 1 runtime error (missing database, unknown session, store error), 2 usage error. Errors go to stderr with the `asx:` prefix; stdout carries only results.
- **Shared filters** (`list`, `search`, `stats`): `--agent` (repeatable), `--repo` (RepoID), `--branch`, `--model` (repeatable), `--subagents=only|exclude`, `--since`, `--until` (`YYYY-MM-DD` in local time, or RFC 3339). They map to `store.SessionFilter` in one function.
- **Output:** human text by default; `--json` prints exactly one JSON document (an object with the results and `next`). JSON field names are lowercase snake_case and are part of the CLI contract (golden-tested). Times print in the local zone in text and RFC 3339 UTC in JSON. Unknown values print as `unknown` in text and `null` in JSON, never 0 (app.md rule); this applies to tokens, cost, model, repo, branch and turn end.
- **Paging:** `--limit` (default and cap from `store.PageSize`) and `--cursor`. Text output ends with the command to fetch the next page when `next` is set. Never load all pages implicitly, except in `show` (below).
- **`list`:** one line per session: agent, session ID, last active, title (`untitled` when there is none), repo/branch, subagent marker.
- **`search <text>`:** flags `--fields` (comma list of `store.SearchField`; default `store.DefaultSearchFields`) and `--sort time|relevance` plus shared filters. Text output groups hits by session (search.md), each hit with field, turn/item position and snippet. Empty query tokens: print nothing, exit 0.
- **`show <agent> <session-id>`:** header from `GetSession` (title, repo, branch, times, usage totals with unknowns), then the turn timeline streamed through `Items` pages: user input, assistant text and tool calls as one line each (`name` + bounded argument summary + OK/failed/pending); reasoning and tool results are collapsed to a one-line size marker unless `--full`. `--turn N` shows one turn. Memory stays bounded by page size; it never holds the whole session.
- **`stats`:** `--by agent|model|repo|day` (default agent) plus shared filters; one row per group with sessions, turns, input/output tokens, cost, and the unknown counts from `store.StatsRow`. Group key `""` prints as `unknown`. Day grouping uses the local zone.
- **`export <agent> <session-id> [--format markdown|json]`:** writes `export.Write` to stdout. No `-o` flag.
- **`status`:** data directory, database size, source count, sources with errors, session count, diagnostics count. Same numbers as `asx-dev status`; share nothing with `asx-dev` beyond `service` (the dev tool is not shipped).
- **`doctor`:** per agent: installed, version (`unknown` if not recorded), data directory and capabilities, from a new `app.Detect(ctx, cfg)` that runs `Detect` on `provider/all` and returns plain values (no provider types leak into `cmd`). Then database path, schema readable or not, sources with errors (path and error), and the latest diagnostics (`--limit`, default 20). Exit 0 even when problems are listed; exit 1 only if `doctor` itself cannot run.
- **Schema mismatch:** if the database exists but has another schema version, read-only open must fail with a message saying the app rebuilds it on next start; never drop or migrate from the CLI.
- **Text width:** no terminal-size detection; snippets use `store.SnippetRunes`, long values are cut with `…` at a fixed width.
- No new dependencies (standard `flag` is enough).

## Acceptance

- `make all` passes; `archtest` passes with `cmd/asx` in `readOnlyPackages` and no new exceptions.
- Tests build their database by running capture on the existing Codex and Claude Code fixture homes (as `internal/app` tests do) into a temp data dir, then call `run`:
  - every command's `--json` output has a golden file (`-update` to rewrite), with time zone fixed in the test;
  - hand-written assertions independent of golden files: session count of `list`; `search` hits grouped per session and paged across `--cursor` without repeats; `show` turn count, tool call states (OK, failed, pending) and that reasoning text is absent without `--full`; `stats` unknown counts and `unknown` key; `export` output equals `export.Write` for the same session;
  - unknown session, bad flags and bad cursor give exit codes 1/2/1 with nothing on stdout;
  - missing database: exit 1, and the data directory is byte-for-byte unchanged (no file created);
  - schema mismatch: exit 1 with the rebuild message, database file unchanged;
  - `show` on a session with more items than one page streams all of them in order (generated test session, not a megabyte golden).
- Manual, recorded in the report: `make dev-real-asx ARGS="..."` for each command against the backfill database (`.local/dev/data-real/backfill/`), with wall time for `list`, a Chinese and an English `search`, `stats --by day`, and `show` of the largest Claude Code session; peak RSS of that `show` (`/usr/bin/time -l`); confirm the data directory's files are unchanged before/after (size and mtime).

**Out of scope:** MCP, the app UI, interactive TUI, colors, shell completion, writing files, cost computation (prices stay unknown).

## Report

`H-report.md` in the Step 1 format, listing each acceptance item with its test name or manual steps and result, commands run, interface changes (expected: `app.Detect` only) and what was not verified.
