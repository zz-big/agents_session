package capture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"sort"
	"time"

	"asx/internal/fswatch"
	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
)

type runState struct {
	engine        *Engine
	ctx           context.Context
	pending       map[model.SourceRef]job
	annotated     map[model.SourceRef]uint64
	active        map[model.SourceRef]struct{}
	recheck       map[model.SourceRef]provider.Provider
	done          chan result
	dirty         *sourceDebouncer
	timer         *time.Timer
	debounce      <-chan time.Time
	events        <-chan fswatch.Event
	watchCancel   context.CancelFunc
	watched       []string
	needReconcile bool
	initial       bool
	fatal         error
	broken        map[model.SourceRef]brokenAt
	failures      map[model.SourceRef]SourceFailure
}

type brokenAt struct {
	fingerprint   model.Fingerprint
	parserVersion int
}

func isBroken(err error) bool {
	return errors.Is(err, provider.ErrBroken) || errors.Is(err, ErrConflict)
}

func newRunState(e *Engine, ctx context.Context) *runState {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	return &runState{
		engine: e, ctx: ctx,
		annotated: make(map[model.SourceRef]uint64), broken: make(map[model.SourceRef]brokenAt), failures: make(map[model.SourceRef]SourceFailure), pending: make(map[model.SourceRef]job), active: make(map[model.SourceRef]struct{}),
		recheck: make(map[model.SourceRef]provider.Provider), done: make(chan result, e.cfg.MaxParallelParse),
		dirty: newSourceDebouncer(e.cfg.Debounce), timer: timer, needReconcile: true, initial: true,
	}
}

func (s *runState) run(cancel context.CancelFunc) error {
	ticker := time.NewTicker(s.engine.cfg.ReconcileInterval)
	defer ticker.Stop()
	for {
		if s.ctx.Err() != nil || s.fatal != nil {
			cancel()
			s.drainWorkers()
			if s.fatal != nil {
				return s.fatal
			}
			return s.ctx.Err()
		}
		if s.needReconcile && !s.engine.isPaused() {
			if err := s.reconcile(); err != nil && s.ctx.Err() == nil {
				s.fatal = err
			}
			s.needReconcile = false
		}
		if s.fatal == nil {
			s.dispatch()
		}
		s.publishStatus()
		if s.fatal != nil {
			continue
		}
		select {
		case <-s.ctx.Done():
		case r := <-s.done:
			s.handleResult(r)
		case <-s.engine.wake:
			s.needReconcile = true
		case <-ticker.C:
			s.needReconcile = true
		case ev, ok := <-s.events:
			s.handleEvent(ev, ok)
		case <-s.debounce:
			s.flushDirty()
		}
	}
}

func (s *runState) close() { s.timer.Stop(); s.stopWatch() }
func (s *runState) stopWatch() {
	if s.watchCancel == nil {
		return
	}
	s.watchCancel()
	if s.events != nil {
		for range s.events {
		}
	}
	s.watchCancel = nil
	s.events = nil
}
func (s *runState) watch(roots []string) error {
	if reflect.DeepEqual(roots, s.watched) {
		return nil
	}
	s.stopWatch()
	ctx, stop := context.WithCancel(s.ctx)
	events, err := s.engine.watcher.Watch(ctx, roots)
	if err != nil {
		stop()
		return fmt.Errorf("capture: watch: %w", err)
	}
	s.events, s.watchCancel = events, stop
	s.watched = append([]string(nil), roots...)
	return nil
}
func (s *runState) isActive(ref model.SourceRef) bool { _, ok := s.active[ref]; return ok }

func (s *runState) enqueueRef(p provider.Provider, ref model.SourceRef) error {
	u, err := p.Stat(s.ctx, ref)
	if errors.Is(err, fs.ErrNotExist) {
		s.forget(ref)
		return nil
	}
	if err != nil {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		return s.record(job{p: p, unit: provider.Unit{Ref: ref}}, err)
	}
	return s.enqueue(p, u)
}

func (s *runState) record(j job, err error) error {
	r := s.engine.fail(s.ctx, j, err)
	if r.storeFailure {
		return r.err
	}
	if r.err != nil {
		s.handleResult(r)
	}
	return nil
}

func (s *runState) enqueue(p provider.Provider, u provider.Unit) error {
	ref := u.Ref
	if !u.Mode.Valid() || u.Ref.Agent != p.Info().Agent {
		return s.record(job{p: p, unit: u}, fmt.Errorf("capture: invalid unit %+v: %w", u, provider.ErrBroken))
	}
	if b, ok := s.broken[ref]; ok {
		if b.parserVersion == p.Info().ParserVersion && b.fingerprint == u.Fingerprint {
			return nil
		}
		delete(s.broken, ref)
	}
	err := s.engine.projects.Admit(s.ctx, p, u)
	if errors.Is(err, projects.ErrExcluded) {
		delete(s.pending, ref)
		s.forget(ref)
		return nil
	}
	if err != nil {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		return s.record(job{p: p, unit: u}, err)
	}
	st, ok, err := s.engine.store.SourceState(s.ctx, ref)
	if err != nil {
		return err
	}
	generation := s.engine.projects.Generation()
	replay := u.Mode == provider.Annotation && s.annotated[ref] != generation
	if replay || !ok || st.LastError != nil || st.ParserVersion != p.Info().ParserVersion || st.Fingerprint != u.Fingerprint {
		s.pending[ref] = job{p: p, unit: u, state: st, generation: generation}
	}
	return nil
}

func (s *runState) reconcile() error {
	var agents []AgentStatus
	var roots []string
	inventories := make([]*provider.Inventory, len(s.engine.providers))
	for i, p := range s.engine.providers {
		detection, err := p.Detect(s.ctx)
		a := AgentStatus{Agent: p.Info().Agent, Detection: detection}
		if err != nil {
			a.Errors++
		} else if detection.Installed {
			inv, err := p.Inventory(s.ctx)
			if err != nil {
				a.Errors++
			} else {
				inventories[i] = &inv
				roots = append(roots, inv.Watch...)
			}
		}
		agents = append(agents, a)
	}
	sort.Strings(roots)
	if err := s.watch(roots); err != nil {
		return err
	}
	for i, p := range s.engine.providers {
		if inventories[i] == nil {
			continue
		}
		units := inventories[i].Units
		if err := s.engine.projects.Observe(s.ctx, p, units); err != nil {
			return err
		}
		agents[i].Sources = len(units)
		s.forgetUndiscovered(agents[i].Agent, units)
		for _, u := range units {
			if s.isActive(u.Ref) {
				s.recheck[u.Ref] = p
				continue
			}
			if err := s.enqueue(p, u); err != nil {
				return err
			}
		}
	}
	now := time.Now()
	s.engine.mu.Lock()
	s.engine.status.Agents = agents
	s.engine.status.LastReconcile = &now
	s.engine.dirty = true
	s.engine.mu.Unlock()
	return nil
}

func (s *runState) nextJob() (job, bool) {
	var selected job
	found := false
	for ref, j := range s.pending {
		if s.isActive(ref) {
			continue
		}
		if !found || j.unit.Modified.After(selected.unit.Modified) || (j.unit.Modified.Equal(selected.unit.Modified) && refLess(ref, selected.unit.Ref)) {
			selected, found = j, true
		}
	}
	return selected, found
}

func (s *runState) dispatch() {
	for len(s.active) < s.engine.cfg.MaxParallelParse {
		j, ok := s.nextJob()
		if !ok {
			return
		}
		s.engine.mu.Lock()
		if s.engine.paused || s.ctx.Err() != nil {
			s.engine.mu.Unlock()
			return
		}
		delete(s.pending, j.unit.Ref)
		s.active[j.unit.Ref] = struct{}{}
		go func() { s.done <- s.engine.runBatch(s.ctx, j) }()
		s.engine.mu.Unlock()
	}
}

func (s *runState) handleResult(r result) {
	delete(s.active, r.job.unit.Ref)
	s.engine.mu.Lock()
	if r.err != nil {
		for i := range s.engine.status.Agents {
			if s.engine.status.Agents[i].Agent == r.job.unit.Ref.Agent {
				s.engine.status.Agents[i].Errors++
			}
		}
	}
	if r.committed {
		s.engine.status.Commits++
	}
	if r.err != nil && !r.storeFailure {
		s.failures[r.job.unit.Ref] = SourceFailure{Ref: r.job.unit.Ref, Error: r.err.Error(), Broken: isBroken(r.err), At: time.Now().UTC()}
	} else if r.err == nil {
		delete(s.failures, r.job.unit.Ref)
	}
	s.engine.status.Failures = sortedFailures(s.failures)
	s.engine.dirty = true
	s.engine.mu.Unlock()
	if r.storeFailure {
		s.fatal = r.err
		return
	}
	if r.err != nil && isBroken(r.err) {
		s.broken[r.job.unit.Ref] = brokenAt{fingerprint: r.job.unit.Fingerprint, parserVersion: r.job.p.Info().ParserVersion}
	} else if r.err == nil {
		delete(s.broken, r.job.unit.Ref)
	}
	if r.job.unit.Mode == provider.Annotation && r.err == nil && !r.more {
		s.annotated[r.job.unit.Ref] = r.job.generation
	}
	if r.more {
		if _, exists := s.pending[r.job.unit.Ref]; !exists {
			s.pending[r.job.unit.Ref] = r.job
		}
		return
	}
	if p, ok := s.recheck[r.job.unit.Ref]; ok {
		delete(s.recheck, r.job.unit.Ref)
		if err := s.enqueueRef(p, r.job.unit.Ref); err != nil {
			s.fatal = err
		}
	}
}

func (s *runState) drainWorkers() {
	for len(s.active) > 0 {
		r := <-s.done
		delete(s.active, r.job.unit.Ref)
		if r.storeFailure && s.fatal == nil {
			s.fatal = r.err
		}
	}
}

func (s *runState) publishStatus() {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	before := e.status.State
	pending := e.status.PendingParses
	defer func() {
		if e.dirty || e.status.State != before || e.status.PendingParses != pending {
			e.notifyLocked()
		}
	}()
	e.status.PendingParses = len(s.pending) + len(s.active)
	switch {
	case s.fatal != nil:
		e.status.State = StateError
	case e.paused:
		e.status.State = StatePaused
	case s.initial && e.status.PendingParses > 0:
		e.status.State = StateBackfill
	default:
		s.initial = false
		e.status.State = StateIdle
	}
}

func (s *runState) armDebounce() {
	if due, ok := s.dirty.next(); ok {
		s.timer.Reset(time.Until(due))
		s.debounce = s.timer.C
	} else {
		s.timer.Stop()
		s.debounce = nil
	}
}
func (s *runState) handleEvent(ev fswatch.Event, ok bool) {
	if !ok {
		s.events = nil
		s.watched = nil
		s.needReconcile = true
		return
	}
	if ev.Overflow {
		s.needReconcile = true
		return
	}
	now := time.Now()
	for _, p := range s.engine.providers {
		route := p.Route(ev.Path)
		if route.Rescan {
			s.needReconcile = true
		}
		for _, ref := range route.Refs {
			s.dirty.add(now, p, ref)
		}
	}
	s.armDebounce()
}
func (s *runState) flushDirty() {
	ready := s.dirty.ready(time.Now())
	s.armDebounce()
	if s.engine.isPaused() {
		s.needReconcile = true
		return
	}
	for _, source := range ready {
		if s.isActive(source.ref) {
			s.recheck[source.ref] = source.provider
		} else if err := s.enqueueRef(source.provider, source.ref); err != nil {
			s.fatal = err
		}
	}
}

func (s *runState) forget(ref model.SourceRef) {
	delete(s.broken, ref)
	if _, ok := s.failures[ref]; !ok {
		return
	}
	delete(s.failures, ref)
	s.engine.mu.Lock()
	s.engine.status.Failures = sortedFailures(s.failures)
	s.engine.dirty = true
	s.engine.mu.Unlock()
}

func (s *runState) forgetUndiscovered(agent model.Agent, units []provider.Unit) {
	found := make(map[model.SourceRef]bool, len(units))
	for _, u := range units {
		found[u.Ref] = true
	}
	for ref := range s.failures {
		if ref.Agent == agent && !found[ref] {
			s.forget(ref)
		}
	}
	for ref := range s.broken {
		if ref.Agent == agent && !found[ref] {
			delete(s.broken, ref)
		}
	}
	for ref := range s.annotated {
		if ref.Agent == agent && !found[ref] {
			delete(s.annotated, ref)
		}
	}
}

func sortedFailures(m map[model.SourceRef]SourceFailure) []SourceFailure {
	out := make([]SourceFailure, 0, len(m))
	for _, f := range m {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return refLess(out[i].Ref, out[j].Ref) })
	return out
}

func refLess(a, b model.SourceRef) bool {
	if a.Agent != b.Agent {
		return a.Agent < b.Agent
	}
	if a.Path != b.Path {
		return a.Path < b.Path
	}
	return a.Unit < b.Unit
}
