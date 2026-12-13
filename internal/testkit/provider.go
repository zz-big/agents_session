package testkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"asx/internal/model"
	"asx/internal/provider"
)

const Agent model.Agent = "fake"

type Provider struct {
	root string
	Gate *Gate

	mu          sync.Mutex
	version     int
	installed   bool
	fail        func(model.SourceRef) error
	parses      map[model.SourceRef]int
	inflight    map[model.SourceRef]int
	maxInflight int
	overlap     bool
}

var _ provider.Provider = (*Provider)(nil)

func NewProvider(home string) *Provider {
	return &Provider{
		root:      filepath.Join(home, ".fake"),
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

func (p *Provider) Identify(_ context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if !p.owns(ref) {
		return provider.SourceProject{}, fmt.Errorf("%w: not a fake source", provider.ErrProjectUnknown)
	}
	return provider.SourceProject{Session: model.SessionKey{Agent: Agent, NativeID: sessionID(ref.Path)}, Cwd: p.root}, nil
}

func (p *Provider) owns(ref model.SourceRef) bool {
	return ref.Agent == Agent && ref.Unit == "" && filepath.Dir(ref.Path) == p.root && filepath.Ext(ref.Path) == ".log"
}

func sessionID(path string) string { return strings.TrimSuffix(filepath.Base(path), ".log") }

func (p *Provider) Detect(context.Context) (provider.Detection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return provider.Detection{Installed: p.installed, DataDir: p.root}, nil
}

func (p *Provider) Inventory(ctx context.Context) (provider.Inventory, error) {
	paths, err := filepath.Glob(filepath.Join(p.root, "*.log"))
	if err != nil {
		return provider.Inventory{}, err
	}
	inv := provider.Inventory{Watch: []string{p.root}}
	for _, path := range paths {
		u, err := p.Stat(ctx, model.SourceRef{Agent: Agent, Path: path})
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return provider.Inventory{}, err
		}
		inv.Units = append(inv.Units, u)
	}
	return inv, nil
}

func (p *Provider) Route(path string) provider.Route {
	ref := model.SourceRef{Agent: Agent, Path: filepath.Clean(path)}
	if !p.owns(ref) {
		return provider.Route{}
	}
	return provider.Route{Refs: []model.SourceRef{ref}}
}

func (p *Provider) Stat(_ context.Context, ref model.SourceRef) (provider.Unit, error) {
	if !p.owns(ref) {
		return provider.Unit{}, fmt.Errorf("not a fake source: %w", provider.ErrBroken)
	}
	fi, err := os.Stat(ref.Path)
	if err != nil {
		return provider.Unit{}, err
	}
	return provider.Unit{Ref: ref, Mode: provider.Incremental, Fingerprint: model.Fingerprint(fmt.Sprintf("%d:%d", fi.Size(), fi.ModTime().UnixNano())), Modified: fi.ModTime()}, nil
}

const prefixMax = 4096

type cursor struct {
	offset int64
	turns  int
	phash  string
}

func (c cursor) encode() model.Cursor {
	return model.Cursor(fmt.Sprintf("v1:%d:%d:%s", c.offset, c.turns, c.phash))
}

func decode(b model.Cursor) (c cursor, start, ok bool) {
	if len(b) == 0 {
		return cursor{}, true, true
	}
	var rest string
	if _, err := fmt.Sscanf(string(b), "v1:%d:%d:%s", &c.offset, &c.turns, &rest); err != nil {
		return cursor{}, false, false
	}
	c.phash = rest
	if c.offset <= 0 || c.turns < 0 || len(c.phash) != sha256.Size*2 || string(c.encode()) != string(b) {
		return cursor{}, false, false
	}
	return c, false, true
}

func hashPrefix(data []byte, offset int64) string {
	sum := sha256.Sum256(data[:min(offset, prefixMax)])
	return hex.EncodeToString(sum[:])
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

	data, err := os.ReadFile(ref.Path)
	if err != nil {
		return provider.ParseResult{}, err
	}
	c, fromStart, ok := decode(cur)
	if !ok || (!fromStart && (int64(len(data)) < c.offset || hashPrefix(data, c.offset) != c.phash)) {
		return provider.ParseResult{Reset: true}, nil
	}

	key := model.SessionKey{Agent: Agent, NativeID: sessionID(ref.Path)}
	var b model.Batch
	start, off := c.offset, c.offset
	for {
		nl := int64(bytes.IndexByte(data[off:], '\n'))
		if nl < 0 {
			break
		}
		if lim.MaxBytes > 0 && off > start && off-start+nl+1 > lim.MaxBytes {
			break
		}
		line := string(data[off : off+nl])
		if strings.HasPrefix(line, "!") {
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: fmt.Sprint(off), Code: model.DiagnosticBadRecord, Message: "bad record"})
		} else {
			b.Items = append(b.Items, model.Item{Session: key, TurnSeq: c.turns, Kind: model.ItemUserMessage, Text: &line, Bytes: nl})
			b.Turns = append(b.Turns, model.Turn{Session: key, Seq: c.turns, End: model.TurnCompleted})
			c.turns++
		}
		off += nl + 1
	}
	if off == start {
		return provider.ParseResult{Next: cur}, nil
	}
	b.Sessions = []model.Session{{Key: key}}
	c.offset = off
	c.phash = hashPrefix(data, off)
	more := bytes.IndexByte(data[off:], '\n') >= 0
	return provider.ParseResult{Batch: b, Next: c.encode(), More: more}, nil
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
