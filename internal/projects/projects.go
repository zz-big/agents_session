// Package projects owns explicit capture authorization, bounded source
// ownership discovery and the commit fence for project selection changes.
package projects

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"sync"

	"asx/internal/model"
	"asx/internal/provider"
)

// ErrExcluded is a deliberate policy decision, not a source or store failure.
var ErrExcluded = errors.New("projects: source excluded")
var ErrConflict = errors.New("projects: source ownership conflict")

type Project struct {
	Cwd       string        `json:"cwd"`
	Agents    []model.Agent `json:"agents"`
	Selected  bool          `json:"selected"`
	Available bool          `json:"available"`
}
type Issue struct {
	Agent   model.Agent `json:"agent"`
	Path    string      `json:"path"`
	Message string      `json:"message"`
}
type Snapshot struct {
	Projects []Project `json:"projects"`
	Selected []string  `json:"selected"`
	Issues   []Issue   `json:"issues"`
}
type source struct {
	description provider.SourceProject
	fingerprint model.Fingerprint
	err         error
}

// Lease binds both the inspected source and the current selection generation.
// Fields are private so callers cannot manufacture capture authorization.
type Lease struct {
	ref         model.SourceRef
	description provider.SourceProject
	generation  uint64
}

func (l *Lease) Shared() bool       { return l.description.Kind == provider.ProjectMetadata }
func (l *Lease) Generation() uint64 { return l.generation }

type Manager struct {
	providers  []provider.Provider
	path       string
	mu         sync.RWMutex // selection and all parse/write fences
	selected   map[string]bool
	generation uint64
	catalogMu  sync.Mutex
	sources    map[model.SourceRef]source
	resolved   map[model.SourceRef]source
	discovery  map[model.Agent]error
}

func New(dataDir string, ps []provider.Provider) (*Manager, error) {
	path := filepath.Join(dataDir, SettingsFile)
	paths, err := loadSettings(path)
	if err != nil {
		return nil, err
	}
	selected := make(map[string]bool)
	for _, path := range paths {
		selected[path] = true
	}
	return &Manager{providers: append([]provider.Provider(nil), ps...), path: path, selected: selected, generation: 1, sources: make(map[model.SourceRef]source), discovery: make(map[model.Agent]error)}, nil
}
func (m *Manager) inspect(ctx context.Context, p provider.Provider, ref model.SourceRef) (source, error) {
	fp, err := p.Fingerprint(ctx, ref)
	if err != nil {
		return source{}, err
	}
	m.catalogMu.Lock()
	previous, exists := m.sources[ref]
	m.catalogMu.Unlock()
	if exists && previous.err == nil && (previous.fingerprint.Size == fp.Size && previous.fingerprint.ModTime.Equal(fp.ModTime)) {
		return previous, nil
	}
	pp, ok := p.(provider.ProjectProvider)
	var description provider.SourceProject
	if !ok {
		err = fmt.Errorf("%w: provider has no project metadata inspector", provider.ErrProjectUnknown)
	} else {
		description, err = pp.DescribeProject(ctx, ref)
	}
	if err == nil && description.Kind == provider.ProjectSession {
		if description.Session.Agent != ref.Agent || description.Session.NativeID == "" || (description.Cwd != "" && !filepath.IsAbs(description.Cwd)) || (description.Cwd == "" && description.ParentID == "") {
			err = fmt.Errorf("%w: invalid session ownership", provider.ErrProjectUnknown)
		} else {
			if description.Cwd != "" {
				description.Cwd = filepath.Clean(description.Cwd)
			}
		}
	} else if err == nil && description.Kind != provider.ProjectMetadata {
		err = fmt.Errorf("%w: invalid source kind", provider.ErrProjectUnknown)
	}
	out := source{description: description, fingerprint: fp, err: err}
	m.catalogMu.Lock()
	m.sources[ref] = out
	m.resolved = nil
	m.catalogMu.Unlock()
	return out, err
}

// Observe updates the candidate catalog but writes no captured data.
func (m *Manager) Observe(ctx context.Context, p provider.Provider, refs []model.SourceRef) error {
	present := make(map[model.SourceRef]bool)
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return err
		}
		present[ref] = true
		if _, err := m.inspect(ctx, p, ref); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			m.catalogMu.Lock()
			v := m.sources[ref]
			v.err = err
			m.sources[ref] = v
			m.resolved = nil
			m.catalogMu.Unlock()
		}
	}
	m.catalogMu.Lock()
	for ref := range m.sources {
		if ref.Agent == p.Agent() && !present[ref] {
			delete(m.sources, ref)
			m.resolved = nil
		}
	}
	delete(m.discovery, p.Agent())
	m.catalogMu.Unlock()
	return nil
}
func (m *Manager) Refresh(ctx context.Context) (Snapshot, error) {
	for _, p := range m.providers {
		refs, err := p.Discover(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return Snapshot{}, ctx.Err()
			}
			m.catalogMu.Lock()
			m.discovery[p.Agent()] = err
			m.catalogMu.Unlock()
			continue
		}
		if err := m.Observe(ctx, p, refs); err != nil {
			return Snapshot{}, err
		}
	}
	return m.Snapshot(), nil
}
func (m *Manager) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.catalogMu.Lock()
	defer m.catalogMu.Unlock()
	out := Snapshot{Projects: []Project{}, Selected: []string{}, Issues: []Issue{}}
	grouped := make(map[string]map[model.Agent]bool)
	for path := range m.selected {
		grouped[path] = make(map[model.Agent]bool)
		out.Selected = append(out.Selected, path)
	}
	for ref, src := range m.resolvedLocked() {
		if src.err != nil {
			out.Issues = append(out.Issues, Issue{ref.Agent, ref.Path, src.err.Error()})
			continue
		}
		if src.description.Kind != provider.ProjectSession {
			continue
		}
		cwd := src.description.Cwd
		if grouped[cwd] == nil {
			grouped[cwd] = make(map[model.Agent]bool)
		}
		grouped[cwd][ref.Agent] = true
	}
	for agent, err := range m.discovery {
		out.Issues = append(out.Issues, Issue{Agent: agent, Message: err.Error()})
	}
	for cwd, providers := range grouped {
		agents := make([]model.Agent, 0, len(providers))
		for agent := range providers {
			agents = append(agents, agent)
		}
		sort.Slice(agents, func(i, j int) bool { return agents[i] < agents[j] })
		out.Projects = append(out.Projects, Project{cwd, agents, m.selected[cwd], len(agents) > 0})
	}
	sort.Strings(out.Selected)
	sort.Slice(out.Projects, func(i, j int) bool { return out.Projects[i].Cwd < out.Projects[j].Cwd })
	sort.Slice(out.Issues, func(i, j int) bool {
		a, b := out.Issues[i], out.Issues[j]
		if a.Agent != b.Agent {
			return a.Agent < b.Agent
		}
		return a.Path < b.Path
	})
	return out
}

// Select waits for current parse/commit fences, atomically saves the exact set,
// then makes it effective. Failure leaves the previous authorization intact.
func (m *Manager) Select(ctx context.Context, paths []string) (Snapshot, error) {
	normalized, err := normalize(paths)
	if err != nil {
		return Snapshot{}, err
	}
	if _, err := m.Refresh(ctx); err != nil {
		return Snapshot{}, err
	}
	m.mu.Lock()
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.catalogMu.Lock()
	known := make(map[string]bool)
	for _, src := range m.resolvedLocked() {
		if src.err == nil && src.description.Kind == provider.ProjectSession {
			known[src.description.Cwd] = true
		}
	}
	m.catalogMu.Unlock()
	for _, path := range normalized {
		if !known[path] && !m.selected[path] {
			m.mu.Unlock()
			return Snapshot{}, fmt.Errorf("projects: directory was not discovered")
		}
	}
	if err := saveSettings(ctx, m.path, normalized); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.selected = make(map[string]bool)
	for _, path := range normalized {
		m.selected[path] = true
	}
	m.generation++
	m.mu.Unlock()
	return m.Snapshot(), nil
}
func (m *Manager) Admit(ctx context.Context, p provider.Provider, ref model.SourceRef) (*Lease, error) {
	src, err := m.inspect(ctx, p, ref)
	if err != nil {
		return nil, errors.Join(ErrExcluded, err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.catalogMu.Lock()
	src = m.resolvedLocked()[ref]
	m.catalogMu.Unlock()
	if src.err != nil {
		return nil, errors.Join(ErrExcluded, src.err)
	}
	lease := &Lease{ref, src.description, m.generation}
	if !m.allowed(lease) {
		return nil, ErrExcluded
	}
	return lease, nil
}
func (m *Manager) allowed(l *Lease) bool {
	return l != nil && l.generation == m.generation && ((l.Shared() && len(m.selected) > 0) || (!l.Shared() && m.selected[l.description.Cwd]))
}
func (m *Manager) Parse(ctx context.Context, l *Lease, p provider.Provider, cursor model.Cursor, limits provider.Limits) (provider.ParseResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.allowed(l) {
		return provider.ParseResult{}, ErrExcluded
	}
	return p.Parse(ctx, l.ref, cursor, limits)
}

// Write also fences resets and source-error writes, not just successful Apply.
func (m *Manager) Write(l *Lease, write func() error) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.allowed(l) {
		return ErrExcluded
	}
	return write()
}
func (m *Manager) Apply(l *Lease, batch model.Batch, write func(model.Batch) error) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.allowed(l) {
		return ErrExcluded
	}
	for _, diagnostic := range batch.Diagnostics {
		if diagnostic.Source != l.ref {
			return fmt.Errorf("%w: foreign diagnostic", ErrConflict)
		}
	}
	if l.Shared() {
		filtered := model.Batch{Diagnostics: append([]model.Diagnostic(nil), batch.Diagnostics...)}
		m.catalogMu.Lock()
		allowed := make(map[model.SessionKey]bool)
		for _, src := range m.resolvedLocked() {
			if src.err == nil && src.description.Kind == provider.ProjectSession && m.selected[src.description.Cwd] {
				allowed[src.description.Session] = true
			}
		}
		m.catalogMu.Unlock()
		for _, title := range batch.Titles {
			if allowed[title.Session] {
				filtered.Titles = append(filtered.Titles, title)
			}
		}
		return write(filtered)
	}
	for _, session := range batch.Sessions {
		if session.Key != l.description.Session || (session.Cwd != nil && filepath.Clean(*session.Cwd) != l.description.Cwd) {
			return fmt.Errorf("%w: project changed; selection requires review", ErrConflict)
		}
	}
	for _, item := range batch.Items {
		if item.Session != l.description.Session {
			return fmt.Errorf("%w: foreign session item", ErrConflict)
		}
	}
	for _, turn := range batch.Turns {
		if turn.Session != l.description.Session {
			return fmt.Errorf("%w: foreign turn", ErrConflict)
		}
	}
	for _, usage := range batch.Usage {
		if usage.Session != l.description.Session {
			return fmt.Errorf("%w: foreign usage", ErrConflict)
		}
	}
	for _, call := range batch.ToolCalls {
		if call.Session != l.description.Session {
			return fmt.Errorf("%w: foreign tool call", ErrConflict)
		}
	}
	for _, title := range batch.Titles {
		if title.Session != l.description.Session {
			return fmt.Errorf("%w: foreign title", ErrConflict)
		}
	}
	return write(batch)
}

// Locate returns project ownership for a bounded set of displayed sessions.
// The catalog, rather than a partial database page, owns the project index.
func (m *Manager) Locate(keys []model.SessionKey) map[model.SessionKey]string {
	wanted := make(map[model.SessionKey]bool, len(keys))
	for _, key := range keys {
		wanted[key] = true
	}
	out := make(map[model.SessionKey]string)
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.catalogMu.Lock()
	defer m.catalogMu.Unlock()
	for _, src := range m.resolvedLocked() {
		if src.err == nil && src.description.Kind == provider.ProjectSession && wanted[src.description.Session] && m.selected[src.description.Cwd] {
			out[src.description.Session] = src.description.Cwd
		}
	}
	return out
}

// resolvedLocked derives inherited ownership from explicit same-agent parent
// identities. No encoded directory or adjacent source supplies a fallback.
// The catalog mutex is held; the source facts themselves remain unchanged.
func (m *Manager) resolvedLocked() map[model.SourceRef]source {
	if m.resolved != nil {
		return m.resolved
	}
	byKey := make(map[model.SessionKey][]source)
	for _, src := range m.sources {
		if src.err == nil && src.description.Kind == provider.ProjectSession {
			key := src.description.Session
			byKey[key] = append(byKey[key], src)
		}
	}
	type result struct {
		cwd string
		err error
	}
	memo := make(map[model.SessionKey]result)
	visiting := make(map[model.SessionKey]bool)
	var resolve func(model.SessionKey) result
	resolve = func(key model.SessionKey) result {
		if v, ok := memo[key]; ok {
			return v
		}
		if visiting[key] {
			return result{err: fmt.Errorf("%w: cyclic parent project", provider.ErrProjectUnknown)}
		}
		visiting[key] = true
		defer delete(visiting, key)
		out := result{}
		for _, src := range byKey[key] {
			value := result{cwd: src.description.Cwd}
			if value.cwd == "" && src.description.ParentID != "" {
				value = resolve(model.SessionKey{Agent: key.Agent, NativeID: src.description.ParentID})
			}
			if value.err != nil {
				out.err = value.err
				continue
			}
			if value.cwd != "" {
				if out.cwd != "" && out.cwd != value.cwd {
					out.err = fmt.Errorf("%w: ambiguous session project", provider.ErrProjectUnknown)
				}
				out.cwd = value.cwd
			}
		}
		if out.cwd == "" && out.err == nil {
			out.err = fmt.Errorf("%w: parent project unavailable", provider.ErrProjectUnknown)
		}
		memo[key] = out
		return out
	}
	out := make(map[model.SourceRef]source, len(m.sources))
	for ref, src := range m.sources {
		if src.err == nil && src.description.Kind == provider.ProjectSession {
			value := resolve(src.description.Session)
			src.description.Cwd = value.cwd
			src.err = value.err
		}
		out[ref] = src
	}
	m.resolved = out
	return out
}
