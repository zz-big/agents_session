package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type record struct {
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	Timestamp string          `json:"timestamp"`
	Ordinal   json.RawMessage `json:"ordinal"`
}
type object map[string]json.RawMessage

func obj(v json.RawMessage) object { var o object; _ = json.Unmarshal(v, &o); return o }
func str(v json.RawMessage) string { var s string; _ = json.Unmarshal(v, &s); return s }
func ptr[T any](v T) *T            { return &v }
func optional(v json.RawMessage) *string {
	if s := str(v); s != "" {
		return &s
	}
	return nil
}
func timestamp(o object, key string, unit time.Duration, fallback *time.Time) *time.Time {
	var n int64
	if json.Unmarshal(o[key], &n) == nil && n > 0 {
		if unit == time.Second {
			return ptr(time.Unix(n, 0).UTC())
		}
		return ptr(time.UnixMilli(n).UTC())
	}
	return fallback
}

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	switch kind, _ := p.KindOf(ref); kind {
	case rolloutSource:
		return linefile.Parse(ctx, ref, cur, lim, decoder(ref.Path), rollouts{})
	case indexSource:
		return linefile.Parse(ctx, ref, cur, lim, nil, sessionIndex{})
	}
	return provider.ParseResult{}, fmt.Errorf("codex: invalid source %s: %w", ref.Path, provider.ErrBroken)
}

func decoder(path string) linefile.Decoder {
	if strings.HasSuffix(path, ".zst") {
		return linefile.Zstd
	}
	return nil
}

type rollouts struct{}

func (rollouts) Start(ref model.SourceRef) (*checkpoint, error) {
	c := &checkpoint{}
	c.bind(ref)
	return c, nil
}

func (rollouts) Resume(ref model.SourceRef, c *checkpoint) bool {
	for _, turn := range c.TurnStates {
		if turn == nil || turn.NextItem < 0 || turn.Turn.Seq < 0 {
			return false
		}
	}
	c.bind(ref)
	return true
}

func (c *checkpoint) bind(ref model.SourceRef) {
	c.fileID = rolloutID(ref.Path)
}

var (
	errIndexEntry = errors.New("invalid session index entry")
	errRollout    = errors.New("invalid rollout record")
)

func (rollouts) Line(_ model.SourceRef, c *checkpoint, offset int64, line []byte, b *model.Batch) error {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return errRollout
	}
	o := obj(r.Payload)
	Catalog.Report(kindOf(r.Type, o), b)
	c.offset = offset
	c.consume(r, o, b)
	return nil
}

var threadID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

func rolloutID(path string) string {
	ids := threadID.FindAllString(filepath.Base(path), -1)
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

type sessionIndex struct{}

func (sessionIndex) Start(model.SourceRef) (*indexCheckpoint, error) { return &indexCheckpoint{}, nil }

func (sessionIndex) Resume(model.SourceRef, *indexCheckpoint) bool { return true }

func (sessionIndex) Line(_ model.SourceRef, _ *indexCheckpoint, _ int64, line []byte, b *model.Batch) error {
	if !indexEntry(line, b) {
		return errIndexEntry
	}
	return nil
}

func indexEntry(line []byte, b *model.Batch) bool {
	var e struct {
		ID         string `json:"id"`
		ThreadName string `json:"thread_name"`
		UpdatedAt  string `json:"updated_at"`
	}
	if json.Unmarshal(line, &e) != nil || e.ID == "" {
		return false
	}
	if e.ThreadName != "" {
		b.Titles = append(b.Titles, model.SessionTitle{Session: model.SessionKey{Agent: Agent, NativeID: e.ID}, Title: e.ThreadName, UpdatedAt: assemble.Time(e.UpdatedAt)})
	}
	return true
}

func number(o object, key string) *int64 {
	var n *int64
	if json.Unmarshal(o[key], &n) != nil {
		return nil
	}
	return n
}
