package testkit

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const Agent model.Agent = "fake"

type Provider struct {
	filesource.Layout
	root string
	Gate *Gate

	mu          sync.Mutex
	version     int
	installed   bool
	fail        func(model.SourceRef) error
	mode        func(model.SourceRef) provider.Mode
	parses      map[model.SourceRef]int
	inflight    map[model.SourceRef]int
	maxInflight int
	overlap     bool
}

var _ provider.Provider = (*Provider)(nil)

func NewProvider(home string) *Provider {
	root := filepath.Join(home, ".fake")
	return &Provider{
		Layout: filesource.Layout{
			Agent: Agent, DataDir: root, Watch: root, Roots: []string{root},
			Descend: func(string, string) bool { return false },
			Match: func(_, rel string) (filesource.Kind, bool) {
				return "log", filepath.Ext(rel) == ".log" && !strings.ContainsRune(rel, filepath.Separator)
			},
			Sources: map[filesource.Kind]filesource.Source{"log": {Parser: linefile.NewSource(logs{}, linefile.Options{})}},
		},
		root:      root,
		Gate:      NewGate(),
		version:   1,
		installed: true,
		parses:    map[model.SourceRef]int{},
		inflight:  map[model.SourceRef]int{},
	}
}

func (p *Provider) Root() string { return p.root }

func (p *Provider) SetVersion(v int) { p.mu.Lock(); p.version = v; p.mu.Unlock() }

func (p *Provider) SetInstalled(ok bool) { p.mu.Lock(); p.installed = ok; p.mu.Unlock() }

func (p *Provider) SetFail(f func(model.SourceRef) error) { p.mu.Lock(); p.fail = f; p.mu.Unlock() }

func (p *Provider) SetMode(f func(model.SourceRef) provider.Mode) {
	p.mu.Lock()
	p.mode = f
	p.mu.Unlock()
}

func (p *Provider) Parses(ref model.SourceRef) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.parses[ref]
}

func (p *Provider) MaxInflight() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.maxInflight
}

func (p *Provider) Overlapped() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.overlap
}

func (p *Provider) Info() provider.Info {
	p.mu.Lock()
	defer p.mu.Unlock()
	return provider.Info{Agent: Agent, DisplayName: "Fake", ParserVersion: p.version}
}

func (p *Provider) Detect(context.Context) (provider.Detection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return provider.Detection{Installed: p.installed, DataDir: p.root}, nil
}

func (p *Provider) moded(u provider.Unit) provider.Unit {
	p.mu.Lock()
	mode := p.mode
	p.mu.Unlock()
	if mode != nil {
		u.Mode = mode(u.Ref)
	}
	return u
}

func (p *Provider) Inventory(ctx context.Context) (provider.Inventory, error) {
	inv, err := p.Layout.Inventory(ctx)
	for i := range inv.Units {
		inv.Units[i] = p.moded(inv.Units[i])
	}
	return inv, err
}

func (p *Provider) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	u, err := p.Layout.Stat(ctx, ref)
	if err != nil {
		return u, err
	}
	return p.moded(u), nil
}

func (p *Provider) Identify(_ context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if _, ok := p.KindOf(ref); !ok {
		return provider.SourceProject{}, fmt.Errorf("%w: not a fake source", provider.ErrProjectUnknown)
	}
	return provider.SourceProject{Session: model.SessionKey{Agent: Agent, NativeID: sessionID(ref.Path)}, Cwd: p.root}, nil
}

func sessionID(path string) string { return strings.TrimSuffix(filepath.Base(path), ".log") }

type lines struct {
	linefile.Recording
}

type logs struct{}

func (logs) Start(ref model.SourceRef) (*lines, error) {
	return &lines{linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: sessionID(ref.Path)})}}, nil
}
func (logs) Resume(*lines) bool { return true }
func (logs) Decode(line []byte) (string, string, error) {
	text := strings.TrimSuffix(string(line), "\n")
	if strings.HasPrefix(text, "!") {
		return "", "", errors.New("bad record")
	}
	return text, "line", nil
}
func (logs) Translate(_ linefile.Location, s *lines, text string) error {
	seq := s.Next(nil, "")
	s.Add(seq, model.ItemUserMessage, text, 0, nil)
	s.Finish(seq, model.TurnCompleted, nil)
	return nil
}

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	p.enter(ref)
	defer p.exit(ref)
	if err := p.Gate.Wait(ctx); err != nil {
		return provider.ParseResult{}, err
	}
	p.mu.Lock()
	fail := p.fail
	p.mu.Unlock()
	if fail != nil {
		if err := fail(ref); err != nil {
			return provider.ParseResult{}, err
		}
	}
	return p.Layout.Parse(ctx, ref, cur, lim)
}

func (p *Provider) enter(ref model.SourceRef) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.parses[ref]++
	p.inflight[ref]++
	if p.inflight[ref] > 1 {
		p.overlap = true
	}
	n := 0
	for _, v := range p.inflight {
		n += v
	}
	p.maxInflight = max(p.maxInflight, n)
}

func (p *Provider) exit(ref model.SourceRef) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inflight[ref]--
}

func Providers(ps ...provider.Provider) []provider.Provider { return ps }
