package capture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/repoid"
	"asx/internal/store"
)

func (e *Engine) commit(ref model.SourceRef, write func(projects.Grant) error) error {
	return e.projects.Commit(ref, write)
}

func (e *Engine) fail(ctx context.Context, j job, err error) result {
	out := result{job: j}
	if ctx.Err() != nil || errors.Is(err, projects.ErrExcluded) || errors.Is(err, fs.ErrNotExist) {
		return out
	}
	commitCtx := context.WithoutCancel(ctx)
	werr := e.commit(j.unit.Ref, func(projects.Grant) error { return e.store.MarkSourceError(commitCtx, j.unit.Ref, err.Error()) })
	if errors.Is(werr, projects.ErrExcluded) {
		return out
	}
	if werr != nil {
		out.err, out.storeFailure = werr, true
		return out
	}
	out.err = err
	return out
}

func (e *Engine) runBatch(ctx context.Context, j job) result {
	out := result{job: j}
	ref := j.unit.Ref
	commitCtx := context.WithoutCancel(ctx)
	storeFailure := func(err error) result {
		if errors.Is(err, projects.ErrExcluded) {
			return out
		}
		out.err, out.storeFailure = err, true
		return out
	}
	reset := func() error {
		if err := e.commit(ref, func(projects.Grant) error { return e.store.ResetSource(commitCtx, ref) }); err != nil {
			return err
		}
		j.state = store.SourceState{Ref: ref}
		return nil
	}
	incremental := j.unit.Mode == provider.Incremental
	version := j.p.Info().ParserVersion
	if incremental && j.state.ParserVersion != 0 && j.state.ParserVersion != version {
		if err := reset(); err != nil {
			return storeFailure(err)
		}
	}
	for {
		var cursor model.Cursor
		var limits provider.Limits
		if incremental {
			cursor, limits = j.state.Cursor, provider.Limits{MaxBytes: e.cfg.MaxBatchBytes}
		}
		res, err := j.p.Parse(ctx, ref, cursor, limits)
		if err != nil {
			return e.fail(ctx, j, err)
		}
		if !incremental && (res.Reset || res.More) {
			return e.fail(ctx, j, fmt.Errorf("capture: whole-unit parse asked to continue: %w", provider.ErrBroken))
		}
		if res.Reset {
			j.resets++
			if j.resets > 1 {
				return e.fail(ctx, j, fmt.Errorf("capture: repeated source reset: %w", provider.ErrBroken))
			}
			if err := reset(); err != nil {
				return storeFailure(err)
			}
			continue
		}
		if res.More && (len(res.Next) == 0 || string(res.Next) == string(j.state.Cursor)) {
			return e.fail(ctx, j, fmt.Errorf("capture: parser made no progress: %w", provider.ErrBroken))
		}
		state := store.SourceState{Ref: ref, ParserVersion: version, Fingerprint: j.state.Fingerprint}
		if incremental {
			state.Cursor = res.Next
		}
		if !res.More {
			state.Fingerprint = j.unit.Fingerprint
		}
		for i := range res.Batch.Diagnostics {
			if res.Batch.Diagnostics[i].At.IsZero() {
				res.Batch.Diagnostics[i].At = time.Now().UTC().Truncate(time.Millisecond)
			}
		}
		deriveRepoIDs(res.Batch.Sessions)
		err = e.commit(ref, func(g projects.Grant) error {
			batch, err := granted(j.unit, g, res.Batch)
			if err != nil {
				return err
			}
			if j.unit.Mode == provider.Replace {
				return e.store.Replace(commitCtx, state, batch)
			}
			return e.store.Apply(commitCtx, state, batch)
		})
		if errors.Is(err, ErrConflict) {
			return e.fail(ctx, j, err)
		}
		if err != nil {
			return storeFailure(err)
		}
		j.state = state
		out.job, out.more, out.committed = j, res.More, true
		return out
	}
}

func granted(u provider.Unit, g projects.Grant, b model.Batch) (model.Batch, error) {
	for _, d := range b.Diagnostics {
		if d.Source != u.Ref {
			return model.Batch{}, fmt.Errorf("%w: foreign diagnostic", ErrConflict)
		}
	}
	if !u.Mode.Session() {
		if len(b.Sessions)+len(b.Turns)+len(b.Items)+len(b.ToolCalls)+len(b.Usage)+len(b.Attachments) > 0 {
			return model.Batch{}, fmt.Errorf("%w: annotation carries session rows", ErrConflict)
		}
		out := model.Batch{Diagnostics: b.Diagnostics}
		for _, t := range b.Titles {
			if g.Covers(t.Session) {
				out.Titles = append(out.Titles, t)
			}
		}
		return out, nil
	}
	keys := make([]model.SessionKey, 0, len(b.Sessions)+len(b.Turns)+len(b.Items)+len(b.ToolCalls)+len(b.Usage)+len(b.Titles)+len(b.Attachments))
	for _, r := range b.Sessions {
		keys = append(keys, r.Key)
		if g.Project.Session.NativeID != "" && r.Cwd != nil && filepath.Clean(*r.Cwd) != g.Project.Cwd {
			return model.Batch{}, fmt.Errorf("%w: project changed; selection requires review", ErrConflict)
		}
	}
	for _, r := range b.Turns {
		keys = append(keys, r.Session)
	}
	for _, r := range b.Items {
		keys = append(keys, r.Session)
	}
	for _, r := range b.ToolCalls {
		keys = append(keys, r.Session)
	}
	for _, r := range b.Usage {
		keys = append(keys, r.Session)
	}
	for _, r := range b.Titles {
		keys = append(keys, r.Session)
	}
	for _, r := range b.Attachments {
		keys = append(keys, r.Session)
	}
	own := g.Project.Session
	if own.NativeID == "" && len(keys) > 0 {
		own = keys[0]
	}
	for _, k := range keys {
		if k != own {
			return model.Batch{}, fmt.Errorf("%w: row of another session", ErrConflict)
		}
	}
	return b, nil
}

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
