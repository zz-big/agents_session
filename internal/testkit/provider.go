// Package testkit provides fakes for engine and integration tests.
package testkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"asx/internal/model"
	"asx/internal/provider"
)

const Agent model.Agent = "fake"

// Provider reads <home>/.fake/*.log. Each file is one session; each line is
// one turn with one user item; a line starting with "!" is a bad record.
// Lines may be of any length. It passes providertest.RunFile.
//
// Hooks are set through methods so they are safe while the engine runs.
// Gate parks each Parse call after it is counted and before it reads.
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

// SetFail makes Parse return f(ref) when that is non-nil; nil clears the hook.
func (p *Provider) SetFail(f func(model.SourceRef) error) { p.mu.Lock(); p.fail = f; p.mu.Unlock() }

func (p *Provider) Parses(ref model.SourceRef) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.parses[ref]
}

// MaxInflight is the most Parse calls observed running at once.
func (p *Provider) MaxInflight() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.maxInflight
}

// Overlapped reports whether one source was ever parsed concurrently.
func (p *Provider) Overlapped() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.overlap
}

func (p *Provider) Agent() model.Agent { return Agent }

func (p *Provider) ParserVersion() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.version
}

func (p *Provider) Capabilities() provider.Capabilities { return provider.Capabilities{} }

func (p *Provider) Detect(context.Context) (provider.Detection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return provider.Detection{Installed: p.installed, DataDir: p.root}, nil
}

func (p *Provider) WatchRoots(context.Context) ([]string, error) { return []string{p.root}, nil }

func (p *Provider) Discover(context.Context) ([]model.SourceRef, error) {
	paths, err := filepath.Glob(filepath.Join(p.root, "*.log"))
	if err != nil {
		return nil, err
	}
	refs := make([]model.SourceRef, len(paths))
	for i, path := range paths {
		refs[i] = model.SourceRef{Agent: Agent, Path: path}
	}
	return refs, nil
}

func (p *Provider) SourceFor(path string) (model.SourceRef, bool) {
	if filepath.Dir(path) != p.root || filepath.Ext(path) != ".log" {
		return model.SourceRef{}, false
	}
	return model.SourceRef{Agent: Agent, Path: path}, true
}

func (p *Provider) Fingerprint(_ context.Context, ref model.SourceRef) (model.Fingerprint, error) {
	fi, err := os.Stat(ref.Path)
	if err != nil {
		return model.Fingerprint{}, err
	}
	return model.Fingerprint{Size: fi.Size(), ModTime: fi.ModTime()}, nil
}

const prefixMax = 4096

// cursor: offset after the last consumed line, turns emitted so far, and the
// hash of the first min(offset, prefixMax) bytes to detect rewrites.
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

	key := model.SessionKey{Agent: Agent, NativeID: strings.TrimSuffix(filepath.Base(ref.Path), ".log")}
	var b model.Batch
	start, off := c.offset, c.offset
	for {
		nl := int64(bytes.IndexByte(data[off:], '\n'))
		if nl < 0 {
			break // no complete line left
		}
		if lim.MaxBytes > 0 && off > start && off-start+nl+1 > lim.MaxBytes {
			break
		}
		line := string(data[off : off+nl])
		if strings.HasPrefix(line, "!") {
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: fmt.Sprint(off), Message: "bad record"})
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
