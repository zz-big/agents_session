# AGENTS.md

asx collects coding-agent sessions (Codex, Claude Code, OpenCode, Grok Build, Kimi, DeepSeek Harness, Antigravity, Pi) on macOS, Windows and Linux (command line only) into one local SQLite database derived from agent files, so one person and their agents can find and continue earlier sessions across agents and across their own machines. A Wails desktop app (`cmd/asx-app`, `frontend/`) and a read-only CLI (`cmd/asx`) share `internal/service`.

## Read first

- `docs/README.md` says which doc or code owns each fact; read the owning doc before changing its area. Docs are in Chinese.
- Goals, constraints and decisions: `docs/README.md`. Packages and contracts: `docs/architecture.md`.

## Never

- Write, create, delete, rename, or change permissions or times of agent files or configuration; run an agent's program. Agent data is the user's. The one exception is installing asx itself: `make install`/`make uninstall`, the release install scripts (`scripts/install.sh`, `scripts/install.ps1`), and the desktop app's agent integrations (only `internal/install`, only on the user's click, uninstalling included, plus linking the bundled command at startup), add or remove only the entry named after the build (`config.Name`: `asx`, or `asx-dev` for a dev build) in a skill folder a provider declares and the command link of the same name, and never touch an entry asx did not write; see `docs/client.md`.
- Point a test at real agent data, or a dev command at anything but the dev database (`~/.asx-dev`, which comes with a `CHANNEL=dev` build; only the Makefile sets `CHANNEL`); dev commands read agent data and never write it.
- Put personal data in code, fixtures or docs: real names, account names, host aliases, home paths, emails, real session IDs. Use placeholders (`/Users/me`, `example.com`, `team/project`). Fixtures are short excerpts with fake paths, prompts, contents and IDs, and no secrets.

## Code

- Only `internal/app` knows concrete implementations, and it only wires them. A new desktop or CLI feature is a method in `internal/service`.
- Fix the cause in the layer that owns it; delete workarounds the fix makes obsolete. Never swallow errors or hide failures behind fallbacks.
- Every record kind a provider meets is declared handled, ignored or a gap, and every enum value its parser depends on is declared; partial support is fine, unreported gaps are not. After changing a provider, run `make dev-check`: classify every `unknown` from the producer's source or a real record, never by guessing, and raise `Info.Verified` only after checking the newer format. See `docs/provider.md`.
- Unimplemented paths return a wrapped `errors.ErrUnsupported`; the owning doc records the gap.
- No comments in code: names, types and test names say what code does; preconditions, pitfalls and reasons go in the owning doc.
- No CJK text in code, `AGENTS.md` or `CLAUDE.md`. UI text goes in `i18n/`.
- A rule a machine can check belongs in `internal/archtest`, not only in prose.

Enforced by tests, so read the failure rather than this list: layering and package registration (`TestLayering`; register every new package in `rules`), agent data read-only (`TestAgentDataIsReadOnly`, and `providertest.RunFile` on a frozen home), provider contract checks (`TestProviderPackagesRunTheSuiteAndPlaceDeclarations`), record gaps matching the agent doc (`TestCatalogGapsAreExactlyTheGapRowsOfTheAgentDoc`), unwrapping error checks (`TestErrorChecksUnwrap`), no comments (`TestNoCommentsInCode`), no CJK (`TestNoCJKInCode`), frontend layering, colors only from tokens and enums matching Go (`TestFrontendLayering`, `TestFrontendColorsComeFromTokens`, `TestFrontendEnumsListTheGoValues`), personal data (`TestNoPersonalDataInCode`, plus your untracked `.git/info/asx-private-terms`), doc links, anchors, test names and paths named in docs (`TestDocLinks`), skill and command folders named only by providers and `internal/install` (`TestOnlyProvidersDeclareSkillFoldersAndOnlyTheInstallPackageNamesThemOtherwise`), UI catalogs with the same keys and placeholders (`TestEveryCatalogHasTheSameKeysAndPlaceholders`).

## Ask first

Explain the trade-off and wait for a yes before:

- Changing a frozen contract: `internal/model`, `internal/provider/provider.go`, `internal/store/store.go`, `storetest`, `providertest`, `archtest`. State the signature, semantics, every caller and the regression scope.
- Adding a dependency. It must be mature, permissively licensed (MIT, BSD, Apache; ISC for frontend), pinned, and get a row in the dependency table of `docs/architecture.md`.
- A larger refactor or a new package.

## Tests

- Tests guard the core only: end-to-end runs (`make stack-test`, `internal/app`, the `cmd/asx` command tests and goldens), contract suites (`storetest.Run`, `providertest.Suite`, the `Desktop` reply fixture), `archtest` rules, and the functions whose failure costs most (capture concurrency, line resume, turn assembly, multi-machine merge, redaction, remote access, path containment). Test names state the behavior; never weaken a failing test to make it pass.
- No test per bug fix or edge case. When a bug shows a gap, extend the fixture, golden or contract suite that should have caught it.
- Stores pass `storetest.Run`; file-based providers run `providertest.Suite` (contract, goldens, coverage and, when they declare a record catalog, catalog checks) on redacted fixtures with golden files (`-update` rewrites them). A rewritten golden needs the behavior change and its reason in your reply.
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
- No task specs, reports, roadmaps or plans under `docs/`: docs describe what exists.

## Commands

```bash
make all          # frontend checks/build + vet + race tests + build
make frontend     # frontend only: install from lockfile, typecheck, tests, rebuild dist
make stack-test   # end-to-end on a fake agent home; see docs/dev.md
```
