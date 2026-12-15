package capture

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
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
	recent        map[model.SourceRef]recentSource
	done          chan result
	dirty         *sourceDebouncer
	timer         *time.Timer
	debounce      <-chan time.Time
	events        <-chan fswatch.Event
	watchCancel   context.CancelFunc
	watched       []string
	roots         map[model.Agent][]string
	retry         <-chan time.Time
	retryAfter    time.Duration
	needReconcile bool
	initial       bool
	fatal         error
	failures      map[model.SourceRef]failure
	agents        []AgentStatus
	lastReconcile *time.Time
	changed       bool
}

type recentSource struct {
	provider    provider.Provider
	fingerprint model.Fingerprint
	modified    time.Time
	unreadable  bool
}

type failure struct {
	broken        bool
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
		annotated: make(map[model.SourceRef]uint64), failures: make(map[model.SourceRef]failure), pending: make(map[model.SourceRef]job), active: make(map[model.SourceRef]struct{}),
		recheck: make(map[model.SourceRef]provider.Provider), recent: make(map[model.SourceRef]recentSource), roots: make(map[model.Agent][]string), done: make(chan result, e.cfg.MaxParallelParse),
		dirty: newSourceDebouncer(e.cfg.Debounce), timer: timer, needReconcile: true, initial: true,
	}
}

func (s *runState) run(cancel context.CancelFunc) error {
	ticker := time.NewTicker(s.engine.cfg.ReconcileInterval)
	defer ticker.Stop()
	var poll <-chan time.Time
	if s.engine.cfg.ActiveWindow > 0 {
		pollTicker := time.NewTicker(s.engine.cfg.Debounce)
		defer pollTicker.Stop()
		poll = pollTicker.C
	}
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
		case <-s.retry:
			s.needReconcile = true
		case ev, ok := <-s.events:
			s.handleEvent(ev, ok)
		case <-s.debounce:
			s.flushDirty()
		case <-poll:
			s.pollRecent()
		}
	}
}

func (s *runState) retrySoon() {
	if s.retry != nil {
		return
	}
	s.retryAfter = min(max(2*s.retryAfter, s.engine.cfg.Debounce), s.engine.cfg.ReconcileInterval)
	s.retry = time.After(s.retryAfter)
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
	if slices.Equal(roots, s.watched) {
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
	return s.enqueueStat(p, ref, u, err)
}

func (s *runState) enqueueStat(p provider.Provider, ref model.SourceRef, u provider.Unit, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		delete(s.recent, ref)
		return s.forget(ref)
	}
	if err != nil {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		if r, ok := s.recent[ref]; ok {
			r.unreadable = true
			s.recent[ref] = r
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
	if f, ok := s.failures[ref]; ok && f.broken && f.parserVersion == p.Info().ParserVersion && f.fingerprint == u.Fingerprint {
		return nil
	}
	err := s.engine.projects.Admit(s.ctx, p, u)
	if errors.Is(err, projects.ErrUnidentified) {
		s.retrySoon()
	}
	if errors.Is(err, projects.ErrExcluded) {
		delete(s.pending, ref)
		delete(s.recent, ref)
		return s.forget(ref)
	}
	if err != nil {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		return s.record(job{p: p, unit: u}, err)
	}
	if window := s.engine.cfg.ActiveWindow; window > 0 && time.Since(u.Modified) < window {
		s.recent[ref] = recentSource{provider: p, fingerprint: u.Fingerprint, modified: u.Modified}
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
	s.retry = nil
	var agents []AgentStatus
	var roots []string
	inventories := make([]*provider.Inventory, len(s.engine.providers))
	for i, p := range s.engine.providers {
		detection, err := p.Detect(s.ctx)
		a := AgentStatus{Agent: p.Info().Agent}
		var inv provider.Inventory
		if err == nil && detection.Installed {
			inv, err = p.Inventory(s.ctx)
		}
		if err != nil {
			a.Errors++
			s.retrySoon()
		} else {
			s.roots[a.Agent] = inv.Watch
			if detection.Installed {
				inventories[i] = &inv
			}
		}
		roots = append(roots, s.roots[a.Agent]...)
		agents = append(agents, a)
	}
	slices.Sort(roots)
	if err := s.watch(roots); err != nil {
		return err
	}
	for i, inv := range inventories {
		if inv != nil {
			agents[i].Sources = len(inv.Units)
		}
	}
	s.agents = agents
	for i, p := range s.engine.providers {
		if inventories[i] == nil {
			continue
		}
		units := inventories[i].Units
		if err := s.engine.projects.Observe(s.ctx, p, units); err != nil {
			return err
		}
		if err := s.forgetUndiscovered(agents[i].Agent, units); err != nil {
			return err
		}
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
	s.lastReconcile, s.changed = &now, true
	if s.retry == nil {
		s.retryAfter = 0
	}
	return nil
}

func (s *runState) nextJob() (job, bool) {
	var selected job
	found := false
	for ref, j := range s.pending {
		if s.isActive(ref) {
			continue
		}
		if !found || j.unit.Modified.After(selected.unit.Modified) || (j.unit.Modified.Equal(selected.unit.Modified) && compareRefs(ref, selected.unit.Ref) < 0) {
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
	if r.err != nil && !r.storeFailure {
		s.failures[r.job.unit.Ref] = failure{
			broken:        isBroken(r.err),
			fingerprint:   r.job.unit.Fingerprint,
			parserVersion: r.job.p.Info().ParserVersion,
		}
	} else if r.err == nil {
		delete(s.failures, r.job.unit.Ref)
	}
	s.changed = true
	if r.storeFailure {
		s.fatal = r.err
		return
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

func (s *runState) agentStatus() []AgentStatus {
	failed := make(map[model.Agent]int)
	for ref := range s.failures {
		failed[ref.Agent]++
	}
	out := slices.Clone(s.agents)
	for i := range out {
		out[i].Errors += failed[out[i].Agent]
	}
	return out
}

func (s *runState) publishStatus() {
	e := s.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	before := e.status.State
	pending := e.status.PendingParses
	defer func() {
		if s.changed || e.status.State != before || e.status.PendingParses != pending {
			s.changed = false
			e.notifyLocked()
		}
	}()
	e.status.Agents = s.agentStatus()
	e.status.LastReconcile = s.lastReconcile
	e.status.PendingParses = len(s.pending) + len(s.active)
	e.status.Err = s.fatal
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

func (s *runState) pollRecent() {
	if s.engine.isPaused() {
		return
	}
	for ref, r := range s.recent {
		if time.Since(r.modified) >= s.engine.cfg.ActiveWindow {
			delete(s.recent, ref)
			continue
		}
		if s.isActive(ref) {
			continue
		}
		u, err := r.provider.Stat(s.ctx, ref)
		if err == nil && u.Fingerprint == r.fingerprint && !r.unreadable {
			continue
		}
		if err != nil && r.unreadable && !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := s.enqueueStat(r.provider, ref, u, err); err != nil {
			s.fatal = err
			return
		}
	}
}

func (s *runState) forget(ref model.SourceRef) error {
	if s.isActive(ref) {
		return nil
	}
	if _, ok := s.failures[ref]; ok {
		delete(s.failures, ref)
		s.changed = true
	}
	st, ok, err := s.engine.store.SourceState(s.ctx, ref)
	if err != nil || !ok || st.LastError == nil {
		return err
	}
	s.changed = true
	return s.engine.store.Apply(s.ctx, st, model.Batch{})
}

func (s *runState) forgetUndiscovered(agent model.Agent, units []provider.Unit) error {
	found := make(map[model.SourceRef]bool, len(units))
	for _, u := range units {
		found[u.Ref] = true
	}
	failed, err := s.engine.store.SourceErrors(s.ctx, 0)
	if err != nil {
		return err
	}
	for _, f := range failed {
		if f.Ref.Agent == agent && !found[f.Ref] {
			if err := s.forget(f.Ref); err != nil {
				return err
			}
		}
	}
	for ref := range s.annotated {
		if ref.Agent == agent && !found[ref] {
			delete(s.annotated, ref)
		}
	}
	for ref := range s.recent {
		if ref.Agent == agent && !found[ref] {
			delete(s.recent, ref)
		}
	}
	return nil
}

func compareRefs(a, b model.SourceRef) int {
	return cmp.Or(cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Unit, b.Unit))
}
