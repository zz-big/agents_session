# AGENTS.md

asx collects coding-agent sessions (Codex, Claude Code, OpenCode, Grok Build, Kimi, DeepSeek Harness) on macOS into one local SQLite database derived from agent files, for personal search and for agents to read earlier sessions; team sharing comes later. A Wails desktop app (`cmd/asx-app`, `frontend/`) and a read-only CLI (`cmd/asx`) share `internal/service`.

## Read first

- `docs/README.md` says which doc or code owns each fact; read the owning doc before changing its area. Docs are in Chinese.
- Constraints and decisions: `docs/overview.md`. Status and next steps: `docs/roadmap.md`. Packages and contracts: `docs/architecture.md`.

## Never

- Write, create, delete, rename, or change permissions or times of agent files or configuration; run an agent's program; use the network. Agent data is the user's. The one exception is installing asx itself: `make install`/`make uninstall`, and the desktop app's agent integrations (only `internal/install`, only on the user's click, plus linking the bundled `asx` command at startup), add or remove only the `asx` entry in a skill folder a provider declares and the `asx` command link, and never touch an entry asx did not write; see `docs/client.md`.
- Point a test at real agent data, or a dev command at anything but the dev database (`ASX_DATA_DIR=~/.asx-dev`, set only by the Makefile); dev commands read agent data and never write it.
- Put personal data in code, fixtures or docs: real names, account names, host aliases, home paths, emails, real session IDs. Use placeholders (`/Users/me`, `example.com`, `team/project`). Fixtures are short excerpts with fake paths, prompts, contents and IDs, and no secrets.

## Code

- Only `internal/app` knows concrete implementations, and it only wires them. A new desktop or CLI feature is a method in `internal/service`.
- Fix the cause in the layer that owns it; delete workarounds the fix makes obsolete. Never swallow errors or hide failures behind fallbacks.
- Unimplemented paths return a wrapped `errors.ErrUnsupported`; the owning doc or `docs/roadmap.md` records the gap.
- No comments in code: names, types and test names say what code does; preconditions, pitfalls and reasons go in the owning doc.
- No CJK text in code, `AGENTS.md` or `CLAUDE.md`. UI text goes in `i18n/`.
- A rule a machine can check belongs in `internal/archtest`, not only in prose.

Enforced by tests, so read the failure rather than this list: layering and package registration (`TestLayering`; register every new package in `rules`), agent data read-only (`TestAgentDataIsReadOnly`, and `providertest.RunFile` on a frozen home), provider contract checks (`TestProviderPackagesRunTheSuiteAndPlaceDeclarations`), unwrapping error checks (`TestErrorChecksUnwrap`), no comments (`TestNoCommentsInCode`), no CJK (`TestNoCJKInCode`), frontend layering and colors only from tokens (`TestFrontendLayering`, `TestFrontendColorsComeFromTokens`), personal data (`TestNoPersonalDataInCode`, plus your untracked `.git/info/asx-private-terms`), doc links, anchors, test names and paths named in docs (`TestDocLinks`), skill and command folders named only by providers and `internal/install` (`TestOnlyProvidersDeclareSkillFoldersAndOnlyTheInstallPackageNamesThemOtherwise`), UI catalogs with the same keys and placeholders (`TestEveryCatalogHasTheSameKeysAndPlaceholders`).

## Ask first

Explain the trade-off and wait for a yes before:

- Changing a frozen contract: `internal/model`, `internal/provider/provider.go`, `internal/store/store.go`, `storetest`, `providertest`, `archtest`. State the signature, semantics, every caller and the regression scope.
- Adding a dependency. It must be mature, permissively licensed (MIT, BSD, Apache; ISC for frontend), pinned, and get a row in the dependency table of `docs/architecture.md`.
- A larger refactor or a new package.

## Tests

- Behavior is locked by tests whose names state it. A bug fix comes with a test that failed before it; never weaken a failing test to make it pass.
- Stores pass `storetest.Run`; file-based providers run `providertest.Suite` (contract, goldens, coverage and, when they declare a record catalog, catalog checks) and ship redacted fixtures, hand-written semantic assertions and golden files (`-update` rewrites them). A rewritten golden needs the behavior change and its reason in your reply.
- Test races deterministically with `testkit.Gate` (park the operation at the critical point), never with sleeps.

## Working

- `make all` passes before you report work as done; then reread the diff as a reviewer.
- After two failed attempts at the same problem, stop and report hypotheses and evidence.
- Ported code keeps its upstream copyright line and gets a row in `THIRD_PARTY_NOTICES.md` with upstream path and commit.
- In the final reply, lead with the result; name behavior and interface changes and anything you could not verify.

## Docs

- Update the owning doc in the same change as the behavior; one fact has one home, other places link to it.
- State current facts only: no dates, status lines, phase or task codes, or change narratives. History lives in git.
- A known limitation says why it is not fixed now and what would fix it.
- No task specs or reports under `docs/`. Update `docs/roadmap.md` when a stage item lands or a next step changes.

## Commands

```bash
make all          # frontend checks/build + vet + race tests + build
make frontend     # frontend only: install from lockfile, typecheck, tests, rebuild dist
make stack-test   # end-to-end on a fake agent home; see docs/dev.md
```
