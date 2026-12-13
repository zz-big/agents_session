package capture

import (
	"context"
	"errors"
	"os"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/repoid"
	"asx/internal/store"
)

func (e *Engine) runBatch(ctx context.Context, j job) result {
	out := result{job: j}
	commitCtx := context.WithoutCancel(ctx)
	write := func(fn func() error) error {
		if j.lease != nil {
			return e.projects.Write(j.lease, fn)
		}
		return fn()
	}
	fail := func(err error) result {
		if ctx.Err() != nil || errors.Is(err, projects.ErrExcluded) {
			return out
		}
		if os.IsNotExist(err) {
			return out
		}
		if writeErr := write(func() error { return e.store.MarkSourceError(commitCtx, j.ref, err.Error()) }); errors.Is(writeErr, projects.ErrExcluded) {
			return out
		} else if writeErr != nil {
			out.err = writeErr
			out.storeFailure = true
		} else {
			out.err = err
		}
		return out
	}
	reset := func() error {
		// Shared metadata replay must preserve titles belonging to retained,
		// currently unselected history. Rewind its cursor without deleting rows.
		if j.lease != nil && j.lease.Shared() {
			j.state = store.SourceState{Ref: j.ref}
			return nil
		}

		if err := write(func() error { return e.store.ResetSource(commitCtx, j.ref) }); err != nil {
			return err
		}
		j.state = store.SourceState{Ref: j.ref}
		return nil
	}
	if j.state.ParserVersion != 0 && j.state.ParserVersion != j.p.ParserVersion() {
		if err := reset(); err != nil {
			if errors.Is(err, projects.ErrExcluded) {
				return out
			}
			out.err = err
			out.storeFailure = true
			return out
		}
	}
	for {
		var res provider.ParseResult
		var err error
		limits := provider.Limits{MaxBytes: e.cfg.MaxBatchBytes}
		if j.lease != nil {
			res, err = e.projects.Parse(ctx, j.lease, j.p, j.state.Cursor, limits)
		} else {
			res, err = j.p.Parse(ctx, j.ref, j.state.Cursor, limits)
		}
		if err != nil {
			return fail(err)
		}
		if res.Reset {
			j.resets++
			if j.resets > 1 {
				return fail(errors.New("capture: repeated source reset"))
			}
			if err := reset(); err != nil {
				if errors.Is(err, projects.ErrExcluded) {
					return out
				}
				out.err = err
				out.storeFailure = true
				return out
			}
			continue
		}
		if res.More && (len(res.Next) == 0 || string(res.Next) == string(j.state.Cursor)) {
			return fail(errors.New("capture: parser made no progress"))
		}
		j.state.Ref = j.ref
		j.state.Cursor = res.Next
		j.state.ParserVersion = j.p.ParserVersion()
		j.state.LastError = nil
		if !res.More {
			j.state.Fingerprint = j.fingerprint
		}
		// Diagnosis time belongs to capture, not deterministic format parsing.
		for i := range res.Batch.Diagnostics {
			if res.Batch.Diagnostics[i].At.IsZero() {
				res.Batch.Diagnostics[i].At = time.Now().UTC().Truncate(time.Millisecond)
			}
		}
		deriveRepoIDs(res.Batch.Sessions)
		// Once Parse produced a batch, finish its atomic commit even on shutdown.
		apply := func(batch model.Batch) error { return e.store.Apply(commitCtx, j.state, batch) }
		if j.lease != nil {
			err = e.projects.Apply(j.lease, res.Batch, apply)
		} else {
			err = apply(res.Batch)
		}
		if errors.Is(err, projects.ErrExcluded) {
			return out
		}
		if errors.Is(err, projects.ErrConflict) {
			return fail(err)
		}
		if err != nil {
			out.err = err
			out.storeFailure = true
			return out
		}
		out.job = j
		out.more = res.More
		return out
	}
}

// deriveRepoIDs makes RepoID a function of Repo for every stored session.
// Providers record only the agent's Repo; filters and permissions rely on one
// derivation, so capture overwrites whatever a provider set.
func deriveRepoIDs(sessions []model.Session) {
	for i := range sessions {
		sessions[i].RepoID = nil
		if repo := sessions[i].Repo; repo != nil {
			if id, ok := repoid.Canonical(*repo); ok {
				sessions[i].RepoID = &id
			}
		}
	}
}
