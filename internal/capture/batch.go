package capture

import (
	"context"
	"errors"
	"os"
	"time"

	"asx/internal/provider"
	"asx/internal/store"
)

func (e *Engine) runBatch(ctx context.Context, j job) result {
	out := result{job: j}
	commitCtx := context.WithoutCancel(ctx)
	fail := func(err error) result {
		if ctx.Err() != nil {
			return out
		}
		if os.IsNotExist(err) {
			return out
		}
		if writeErr := e.store.MarkSourceError(commitCtx, j.ref, err.Error()); writeErr != nil {
			out.err = writeErr
			out.storeFailure = true
		} else {
			out.err = err
		}
		return out
	}
	reset := func() error {
		if err := e.store.ResetSource(commitCtx, j.ref); err != nil {
			return err
		}
		j.state = store.SourceState{Ref: j.ref}
		return nil
	}
	if j.state.ParserVersion != 0 && j.state.ParserVersion != j.p.ParserVersion() {
		if err := reset(); err != nil {
			out.err = err
			out.storeFailure = true
			return out
		}
	}
	for {
		res, err := j.p.Parse(ctx, j.ref, j.state.Cursor, provider.Limits{MaxBytes: e.cfg.MaxBatchBytes})
		if err != nil {
			return fail(err)
		}
		if res.Reset {
			j.resets++
			if j.resets > 1 {
				return fail(errors.New("capture: repeated source reset"))
			}
			if err := reset(); err != nil {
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
		// Once Parse produced a batch, finish its atomic commit even on shutdown.
		if err := e.store.Apply(commitCtx, j.state, res.Batch); err != nil {
			out.err = err
			out.storeFailure = true
			return out
		}
		out.job = j
		out.more = res.More
		return out
	}
}
