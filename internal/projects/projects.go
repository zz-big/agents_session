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

var ErrExcluded = errors.New("projects: source excluded")

type Grant struct {
	Project provider.SourceProject
	Covers  func(model.SessionKey) bool
}

type Project struct {
	Cwd       string        `json:"cwd"`
	Agents    []model.Agent `json:"agents"`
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
	mode        provider.Mode
	project     provider.SourceProject
	fingerprint model.Fingerprint
	err         error
}

type Manager struct {
	providers  []provider.Provider
	path       string
	mu         sync.RWMutex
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
	return &Manager{providers: ps, path: path, selected: selected, generation: 1, sources: make(map[model.SourceRef]source), discovery: make(map[model.Agent]error)}, nil
}

func (m *Manager) inspect(ctx context.Context, p provider.Provider, u provider.Unit) (source, error) {
	m.catalogMu.Lock()
	previous, exists := m.sources[u.Ref]
	m.catalogMu.Unlock()
	if exists && previous.err == nil && previous.mode == u.Mode && previous.fingerprint == u.Fingerprint {
		return previous, nil
	}
	out := source{mode: u.Mode, fingerprint: u.Fingerprint}
	if u.Mode.Session() {
		out.project, out.err = p.Identify(ctx, u.Ref)
		if out.err == nil {
			out.project, out.err = validProject(u.Ref, out.project)
		}
	}
	m.catalogMu.Lock()
	m.sources[u.Ref] = out
	m.resolved = nil
	m.catalogMu.Unlock()
	return out, out.err
}

func validProject(ref model.SourceRef, p provider.SourceProject) (provider.SourceProject, error) {
	if p.Session.Agent != ref.Agent || p.Session.NativeID == "" || (p.Cwd != "" && !filepath.IsAbs(p.Cwd)) || (p.Cwd == "" && p.ParentID == "") {
		return provider.SourceProject{}, fmt.Errorf("%w: invalid session ownership", provider.ErrProjectUnknown)
	}
	if p.Cwd != "" {
		p.Cwd = filepath.Clean(p.Cwd)
	}
	return p, nil
}

func (m *Manager) Observe(ctx context.Context, p provider.Provider, units []provider.Unit) error {
	present := make(map[model.SourceRef]bool)
	for _, u := range units {
		if err := ctx.Err(); err != nil {
			return err
		}
		present[u.Ref] = true
		if _, err := m.inspect(ctx, p, u); err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	m.catalogMu.Lock()
	for ref := range m.sources {
		if ref.Agent == p.Info().Agent && !present[ref] {
			delete(m.sources, ref)
			m.resolved = nil
		}
	}
	delete(m.discovery, p.Info().Agent)
	m.catalogMu.Unlock()
	return nil
}
func (m *Manager) Refresh(ctx context.Context) (Snapshot, error) {
	for _, p := range m.providers {
		inv, err := p.Inventory(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return Snapshot{}, ctx.Err()
			}
			m.catalogMu.Lock()
			m.discovery[p.Info().Agent] = err
			m.catalogMu.Unlock()
			continue
		}
		if err := m.Observe(ctx, p, inv.Units); err != nil {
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
		if !src.mode.Session() {
			continue
		}
		if root := m.coveringLocked(src.project.Cwd); root != "" {
			grouped[root][ref.Agent] = true
		}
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
		out.Projects = append(out.Projects, Project{cwd, agents, len(agents) > 0})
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

func (m *Manager) coveringLocked(cwd string) string {
	if cwd == "" {
		return ""
	}
	for path := cwd; ; path = filepath.Dir(path) {
		if m.selected[path] {
			return path
		}
		if parent := filepath.Dir(path); parent == path {
			return ""
		}
	}
}

func (m *Manager) Owner(cwd string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.coveringLocked(filepath.Clean(cwd))
}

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
func (m *Manager) Generation() uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.generation
}

func (m *Manager) Admit(ctx context.Context, p provider.Provider, u provider.Unit) error {
	if _, err := m.inspect(ctx, p, u); err != nil {
		return errors.Join(ErrExcluded, err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.catalogMu.Lock()
	src, ok := m.resolvedLocked()[u.Ref]
	m.catalogMu.Unlock()
	return m.admittedLocked(src, ok)
}

func (m *Manager) admittedLocked(src source, ok bool) error {
	switch {
	case !ok:
		return ErrExcluded
	case src.err != nil:
		return errors.Join(ErrExcluded, src.err)
	case src.mode.Session() && m.coveringLocked(src.project.Cwd) != "":
		return nil
	case !src.mode.Session() && len(m.selected) > 0:
		return nil
	}
	return ErrExcluded
}

func (m *Manager) Commit(ref model.SourceRef, write func(Grant) error) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.catalogMu.Lock()
	resolved := m.resolvedLocked()
	src, ok := resolved[ref]
	var covered map[model.SessionKey]bool
	if ok && !src.mode.Session() {
		covered = make(map[model.SessionKey]bool)
		for _, s := range resolved {
			if s.err == nil && s.mode.Session() && m.coveringLocked(s.project.Cwd) != "" {
				covered[s.project.Session] = true
			}
		}
	}
	m.catalogMu.Unlock()
	if err := m.admittedLocked(src, ok); err != nil {
		return err
	}
	return write(Grant{Project: src.project, Covers: func(k model.SessionKey) bool { return covered[k] }})
}

func (m *Manager) resolvedLocked() map[model.SourceRef]source {
	if m.resolved != nil {
		return m.resolved
	}
	byKey := make(map[model.SessionKey][]source)
	for _, src := range m.sources {
		if src.err == nil && src.mode.Session() {
			key := src.project.Session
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
			value := result{cwd: src.project.Cwd}
			if value.cwd == "" && src.project.ParentID != "" {
				value = resolve(model.SessionKey{Agent: key.Agent, NativeID: src.project.ParentID})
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
		if src.err == nil && src.mode.Session() {
			value := resolve(src.project.Session)
			src.project.Cwd = value.cwd
			src.err = value.err
		}
		out[ref] = src
	}
	m.resolved = out
	return out
}
