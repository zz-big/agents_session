# D: Capture engine

**Implement** `capture.Engine` in `internal/capture`.

**Read:** `docs/capture.md` (the rules this task implements), `internal/capture/engine.go`, `internal/provider/provider.go`, `internal/store/store.go`, `testkit`, `memstore`.

**Decisions for this task**
- Test only with `testkit.Provider`, `testkit.Watcher`, `testkit.Store` (wraps `memstore`) and their `Gate`s; tasks A-C are not needed. Control timing with gates, not sleeps; wait on them with `Gate.AwaitArrival` / `testkit.Recv` (both have deadlines) and release gates and contexts in `t.Cleanup`. D owns `testkit`; extend it if needed, keeping it passing `providertest.RunFile`.
- Uninstalled providers are skipped, reported in `Status`, and re-checked on each reconcile.
- `Status` is safe from any goroutine: `backfill` until the initial queue drains, then `idle`; `paused`; `error` if the store fails.
- Wake detection is not here; the app will call `ReconcileNow`.

**Acceptance:** one test per rule in `docs/capture.md`, plus:
- A second reconcile with no changes calls no `Parse`.
- Several events within the debounce window cause one run.
- Cancelling `Run` while `Apply` is parked (`testkit.Store.Gate`), then opening the gate: `Run` returns only after that `Apply` succeeds, its data is in the store and the source cursor has advanced. (`testkit.Store` fails a commit whose context was cancelled, so committing with `Run`'s context fails this test.) A new engine on the same store then drains the rest without duplicates.
- No two concurrent runs of one source (`testkit.Provider.Overlapped`); global limit respected (`MaxInflight`).
- Passes under `-race`; short durations from config; no flaky sleeps.

**Out of scope:** upload, wake detection, UI.
