package codex

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
	"github.com/klauspost/compress/zstd"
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
func at(v string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return nil
	}
	t = t.UTC().Truncate(time.Millisecond)
	return &t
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

// Parse streams one batch. Compressed cursors refer to uncompressed bytes;
// replay to the offset is bounded in memory and never extracts files to disk.
func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	c, ok := decode(cur)
	if !ok {
		return provider.ParseResult{Reset: true}, nil
	}
	c.fileID = rolloutID(ref.Path)
	var dec linefile.Decoder
	if strings.HasSuffix(ref.Path, ".zst") {
		dec = func(r io.Reader) (io.Reader, func(), error) {
			d, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(128<<20))
			if err != nil {
				return nil, nil, err
			}
			return d, d.Close, nil
		}
	}
	index := filepath.Base(ref.Path) == "session_index.jsonl"
	var b model.Batch
	res, err := linefile.Read(ctx, ref.Path, c.Position, lim.MaxBytes, dec, func(offset int64, line []byte) {
		if index {
			if !indexEntry(line, &b) {
				b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: strconv.FormatInt(offset, 10), Message: "invalid session index entry"})
			}
			return
		}
		var r record
		if json.Unmarshal(line, &r) != nil || r.Type == "" {
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: strconv.FormatInt(offset, 10), Message: "invalid rollout record"})
			return
		}
		c.consume(r, &b)
	})
	if err != nil || res.Reset {
		return provider.ParseResult{Reset: res.Reset}, err
	}
	if res.Next == c.Position {
		return provider.ParseResult{Next: cur}, nil
	}
	c.Position = res.Next
	next, err := c.encode()
	if err != nil {
		return provider.ParseResult{}, err
	}
	return provider.ParseResult{Batch: b, Next: next, More: res.More}, nil
}

var threadID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// rolloutID is the thread id Codex puts at the end of a rollout file name
// (rollout-<time>-<id>.jsonl[.zst]), or "" when the name carries none.
func rolloutID(path string) string {
	ids := threadID.FindAllString(filepath.Base(path), -1)
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

// indexEntry turns one session_index.jsonl line into a title; a later line
// for the same session replaces the earlier title.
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
		b.Titles = append(b.Titles, model.SessionTitle{Session: model.SessionKey{Agent: Agent, NativeID: e.ID}, Title: e.ThreadName, UpdatedAt: at(e.UpdatedAt)})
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
