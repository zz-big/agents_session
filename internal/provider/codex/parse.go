package codex

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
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
	f, err := os.Open(ref.Path)
	if err != nil {
		return provider.ParseResult{}, err
	}
	defer f.Close()
	var input io.Reader = f
	if strings.HasSuffix(ref.Path, ".zst") {
		dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(128<<20))
		if err != nil {
			return provider.ParseResult{}, err
		}
		defer dec.Close()
		input = dec
	}
	prefix := make([]byte, min(c.Offset, 4096))
	if _, err = io.ReadFull(input, prefix); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return provider.ParseResult{Reset: true}, nil
		}
		return provider.ParseResult{}, err
	}
	h := sha256.Sum256(prefix)
	if len(cur) > 0 && hex.EncodeToString(h[:]) != c.Prefix {
		return provider.ParseResult{Reset: true}, nil
	}
	if skip := c.Offset - int64(len(prefix)); skip > 0 {
		if input == f {
			fi, err := f.Stat()
			if err != nil {
				return provider.ParseResult{}, err
			}
			if fi.Size() < c.Offset {
				return provider.ParseResult{Reset: true}, nil
			}
			_, err = f.Seek(c.Offset, io.SeekStart)
			if err != nil {
				return provider.ParseResult{}, err
			}
		} else {
			if _, err = io.CopyN(io.Discard, input, skip); err != nil {
				if err == io.EOF {
					return provider.ParseResult{Reset: true}, nil
				}
				return provider.ParseResult{}, err
			}
		}
	}
	index := filepath.Base(ref.Path) == "session_index.jsonl"
	reader := bufio.NewReaderSize(input, 64<<10)
	var b model.Batch
	start := c.Offset
	for {
		if err = ctx.Err(); err != nil {
			return provider.ParseResult{}, err
		}
		line, readErr := reader.ReadBytes('\n')
		if readErr != nil {
			if readErr != io.EOF {
				return provider.ParseResult{}, readErr
			}
			break
		}
		offset := c.Offset
		c.Offset += int64(len(line))
		if len(prefix) < 4096 {
			prefix = append(prefix, line[:min(4096-len(prefix), len(line))]...)
		}
		if index {
			if !indexEntry(line, &b) {
				b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: strconv.FormatInt(offset, 10), Message: "invalid session index entry"})
			}
		} else {
			var r record
			if json.Unmarshal(line, &r) != nil || r.Type == "" {
				b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: strconv.FormatInt(offset, 10), Message: "invalid rollout record"})
			} else {
				c.consume(r, &b)
			}
		}
		if lim.MaxBytes > 0 && c.Offset-start >= lim.MaxBytes {
			break
		}
	}
	if c.Offset == start {
		return provider.ParseResult{Next: cur}, nil
	}
	// Peek for another complete record without consuming it. ReadBytes permits
	// arbitrarily long lines; an incomplete suffix is left for a later append.
	tail, readErr := reader.ReadBytes('\n')
	if readErr != nil && readErr != io.EOF {
		return provider.ParseResult{}, readErr
	}
	more := len(tail) > 0 && tail[len(tail)-1] == '\n'
	sum := sha256.Sum256(prefix)
	c.Prefix = hex.EncodeToString(sum[:])
	next, err := c.encode()
	if err != nil {
		return provider.ParseResult{}, err
	}
	return provider.ParseResult{Batch: b, Next: next, More: more}, nil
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
