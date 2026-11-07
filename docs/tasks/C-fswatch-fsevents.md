# C: FSEvents watcher

**Implement** `fswatch.Watcher` in `internal/fswatch/fsevents_darwin.go`.

**Read:** `internal/fswatch/fswatch.go`, `docs/overview.md` (decision 4).

**Decisions for this task**
- Port agentsview `internal/fsevents/` (cgo bridge + Go side).
- File-level events; latency a few hundred milliseconds (pick and note it).
- Dropped events, must-scan-subdirs or root changes produce `Event{Overflow: true}`.
- Buffered channel; if the consumer lags, drop events and send one Overflow instead of blocking the callback.
- On ctx done: stop and release the stream, then close the channel.

**Acceptance (temp dirs)**
- Create, append and rename under a root produce an event with that path; changes outside roots produce nothing.
- Cancel closes the channel; repeated Watch/cancel cycles leak no goroutines.
- Overflow flag handling is unit-tested.
- `make all` builds without linker warnings.

**Out of scope:** debouncing, agent filtering, other platforms.
