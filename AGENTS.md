# Implementation Guide

Start with `docs/README.md`: it says which document or code owns each kind of fact. Docs are in Chinese. Product and technical constraints are in `docs/overview.md`; current status and next steps in `docs/roadmap.md`.

## Rules

### Code and layering

- Interfaces and types live in code; tests verify behavior (`storetest`, `providertest`); layering and code rules live in `archtest`. Usage, ownership, lifecycle and the reasons behind a design live in the owning doc under `docs/` (see `docs/README.md`); docs link to tests rather than duplicating detailed acceptance cases.
- Only `internal/app` knows concrete implementations, and it only wires them: no business logic there. A new feature for the desktop or the CLI is a method in `internal/service`, shared by Wails bindings and commands.
- Frozen contracts: `internal/model`, `internal/provider/provider.go`, `internal/store/store.go`, `storetest`, `providertest`, `memstore` and `archtest`. If one must change, propose it first with the signature, semantics, every caller and the regression scope; keep it minimal, update the owning doc, and say why in your report.
- `make all` must pass. Register every new package in `archtest`.
- No comments in code (Go, C, frontend TS/JS, CSS, HTML): they drift from the code and mislead the next reader. Say what code does through names and types, lock behavior in tests whose names state it, and put preconditions, pitfalls and reasons in the owning doc. The only exceptions are compiler directives (`//go:`, `//export`, `//line`), the cgo preamble, ported-code copyright lines and `/* @vite-ignore */`; `archtest` (`TestNoCommentsInCode`) enforces this.
- Unimplemented paths return a wrapped `errors.ErrUnsupported`; the owning doc or `docs/roadmap.md` records the gap until it is implemented.
- No CJK text in code, `AGENTS.md` or `CLAUDE.md`. UI text goes in `i18n/`, docs in `docs/`.

### Providers and agent data

- Every file-based provider (append-only, newline-delimited) passes `providertest.RunFile`; database-backed providers such as OpenCode get their own contract when implemented. Every provider ships redacted fixtures, hand-written semantic assertions, and golden files (`providertest.Golden`, `-update` to rewrite). When you rewrite golden files, state in your report which behavior changed and why.
- Fixture redaction: short excerpts only; replace paths, prompts, file contents and IDs with fakes; no secrets, tokens, emails or hostnames.
- Agent data is read-only: never write, create, delete, rename, or change permissions or times of agent files or configuration, never run an agent's program, no network. `archtest` (`TestAgentDataIsReadOnly`) checks the provider, fswatch and capture packages; `providertest.RunFile` runs every provider on a read-only home and fails if anything under it changes.
- No personal data anywhere in code, fixtures or docs: no real names, account names, host aliases, home paths, emails or real session IDs. Use placeholders (`/Users/me`, `example.com`, `team/project`). `archtest` checks generic patterns, plus the terms in your local, untracked `.git/info/asx-private-terms` (one per line).

### Dependencies and ported code

- New dependencies: mature, permissively licensed (MIT, BSD, Apache; ISC for frontend packages), pinned in `go.mod` or `frontend/package-lock.json`; add the reason to the dependency table in `docs/architecture.md`.
- Ported code keeps its upstream copyright line (agentsview: `// Copyright (c) 2026 Kenn Software LLC, MIT License.`) and gets a row in `THIRD_PARTY_NOTICES.md` with upstream path and commit.

### Docs

- Docs state current facts only: no status lines, dates, phase or task codes, or "this round" narratives in design docs. Update the owning doc in the same change as the behavior.
- Do not add task specs or reports under `docs/`. Task scope and acceptance come in the conversation or an issue; the report goes in the PR description or the final reply, and history lives in git. Update `docs/roadmap.md` when a stage item lands or a next step changes.

### Done and report

- A task is done only when each automated acceptance item has a named test that exists and passes, and each manual check is recorded in the report with its steps and result.
- Report format:

  ```
  | Acceptance item | Test name or manual steps | Result |
  |---|---|---|
  | Restart resumes from cursor | TestRestartResumes | pass |

  Commands run: ...
  Behavior changes: ...
  Interface changes: none, or what and why
  Not verified: ...
  ```

## Commands

```bash
make all          # frontend checks/build + vet + race tests + build
make frontend     # frontend only: install from lockfile, typecheck, tests, rebuild dist
make stack-test   # end-to-end on a fake agent home; see docs/dev.md
```

Never point a test or dev command at real data except through the `dev-real-*` targets, which only read it.
