# A: SQLite store

**Implement** `store.Store` in `internal/store/sqlite`.

**Read:** `internal/store/store.go`, `storetest`, `memstore` (reference semantics), `docs/data-model.md`, `docs/capture.md` (local database section).

**Decisions for this task**
- Driver: `modernc.org/sqlite` (pure Go).
- ReadWrite: WAL, busy timeout, foreign keys; creates the schema. ReadOnly: `mode=ro` + `query_only`; never creates or migrates; fails clearly if the file is missing.
- Each derived row records the source that produced it, so `ResetSource` is exact.
- Schema version mismatch in ReadWrite: drop and recreate everything.
- Create `items_fts` (FTS5, `trigram`) and keep it in sync; `Search` and `Stats` stay `ErrUnsupported` in this step.

**Acceptance**
- `storetest.Run` passes.
- A failure mid-`Apply` leaves no partial rows and the previous source state.
- A ReadOnly handle reads while a ReadWrite handle writes; ReadOnly rejects writes and does not create a missing file.
- A schema version bump recreates the database.

**Out of scope:** search and stats queries, settings, upload queue.
