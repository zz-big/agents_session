package codex

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"github.com/klauspost/compress/zstd"
)

type checkpoint struct {
	Version       int
	Offset        int64
	Prefix        string
	Session       model.Session
	Turn          model.Turn
	Turns         int
	Items         int
	Seen          map[string]int
	Tools         map[string]model.ToolCall
	LastTotal     string
	LastReasoning *model.Item
}
type envelope struct {
	State json.RawMessage
	Sum   string
}

func (c checkpoint) encode() (model.Cursor, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	return json.Marshal(envelope{data, hex.EncodeToString(sum[:])})
}
func decode(cur model.Cursor) (checkpoint, bool) {
	c := checkpoint{Version: 2}
	if len(cur) == 0 {
		return c, true
	}
	var e envelope
	if json.Unmarshal(cur, &e) != nil {
		return c, false
	}
	sum := sha256.Sum256(e.State)
	if hex.EncodeToString(sum[:]) != e.Sum || json.Unmarshal(e.State, &c) != nil {
		return c, false
	}
	return c, c.Version == 2 && c.Offset > 0 && c.Turns >= 0 && c.Items >= 0 && len(c.Prefix) == 64
}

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
		var r record
		if json.Unmarshal(line, &r) != nil || r.Type == "" {
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: strconv.FormatInt(offset, 10), Message: "invalid rollout record"})
		} else {
			c.consume(r, &b)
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
func (c *checkpoint) open(id string, t *time.Time, b *model.Batch) {
	if c.Turn.NativeID != nil && *c.Turn.NativeID == id {
		return
	}
	c.Turn = model.Turn{Session: c.Session.Key, Seq: c.Turns, NativeID: ptr(id), StartedAt: t, End: model.TurnOpen}
	c.Turns++
	c.Items = 0
	c.Seen = map[string]int{}
	c.Tools = map[string]model.ToolCall{}
	c.LastReasoning = nil
	b.Turns = append(b.Turns, c.Turn)
}
func (c *checkpoint) consume(r record, b *model.Batch) {
	o := obj(r.Payload)
	t := at(r.Timestamp)
	if r.Type == "session_meta" {
		id := str(o["id"])
		if id == "" {
			return
		}
		c.Session = model.Session{Key: model.SessionKey{Agent: Agent, NativeID: id}, Cwd: optional(o["cwd"]), AgentVersion: optional(o["cli_version"]), StartedAt: at(str(o["timestamp"]))}
		if c.Session.StartedAt == nil {
			c.Session.StartedAt = t
		}
		git := obj(o["git"])
		c.Session.Branch = optional(git["branch"])
		c.Session.Repo = optional(git["repository_url"])
		c.Session.ParentID = optional(obj(obj(obj(o["source"])["subagent"])["thread_spawn"])["parent_thread_id"])
		if c.Session.ParentID == nil {
			c.Session.ParentID = optional(o["parent_thread_id"])
		}

		// Forked rollouts can start with inherited metadata followed by their own.
		// Keep the header provisional until activity begins, across batch boundaries.
		return
	} else if c.Session.Key.NativeID == "" {
		return
	}
	if t != nil {
		c.Session.LastActiveAt = t
	}
	switch r.Type {
	case "event_msg":
		switch str(o["type"]) {
		case "task_started":
			c.open(str(o["turn_id"]), timestamp(o, "started_at", time.Second, t), b)
		case "task_complete", "turn_aborted":
			if c.Turns > 0 {
				c.Turn.End = model.TurnCompleted
				if str(o["type"]) == "turn_aborted" {
					c.Turn.End = model.TurnInterrupted
				}
				if len(o["error"]) > 0 && string(o["error"]) != "null" {
					c.Turn.End = model.TurnError
				}
				c.Turn.EndedAt = timestamp(o, "completed_at", time.Second, t)
				b.Turns = append(b.Turns, c.Turn)
			}
		case "item_completed":
			if c.Turns == 0 || c.Turn.NativeID == nil || *c.Turn.NativeID != str(o["turn_id"]) {
				c.open(str(o["turn_id"]), t, b)
			}
			c.item(obj(o["item"]), timestamp(o, "completed_at_ms", time.Millisecond, t), b)
		case "token_count":
			info := obj(o["info"])
			c.usage(obj(info["last_token_usage"]), info["total_token_usage"], "", r.Ordinal, b)
		}
	case "response_item":
		if str(o["type"]) == "reasoning" && c.LastReasoning != nil {
			item := *c.LastReasoning
			item.Bytes = int64(len(text(obj(r.Payload)["summary"]))) + int64(len(str(o["encrypted_content"])))
			// The completed stream precedes the corresponding raw reasoning record.
			// Replacing its row adds byte metadata without duplicating its text.
			if item.Text != nil {
				item.Bytes = int64(len(*item.Text)) + int64(len(str(o["encrypted_content"])))
			}
			b.Items = append(b.Items, item)
			c.LastReasoning = nil
		}
	case "turn_context":
		if c.Turns > 0 {
			c.Turn.Model = optional(o["model"])
			b.Turns = append(b.Turns, c.Turn)
		}
	case "token_usage_record":
		c.usage(obj(o["usage"]), o["thread_token_usage"], str(o["response_id"]), r.Ordinal, b)
	}
	if c.Turns > 0 {
		b.Sessions = []model.Session{c.Session}
	}
}
func text(v json.RawMessage) string {
	if len(v) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	var a []json.RawMessage
	if json.Unmarshal(v, &a) == nil {
		var parts []string
		for _, v := range a {
			if s := text(v); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	o := obj(v)
	if s := str(o["text"]); s != "" {
		return s
	}
	return ""
}
func compact(v json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, v) == nil {
		return b.String()
	}
	return ""
}
func (c *checkpoint) add(kind model.ItemKind, value string, raw int64, t *time.Time, b *model.Batch) int {
	seq := c.Items
	c.Items++
	item := model.Item{Session: c.Session.Key, TurnSeq: c.Turn.Seq, Seq: seq, Kind: kind, At: t, Bytes: raw}
	if value != "" {

		item.Text = &value
	}
	b.Items = append(b.Items, item)
	return seq
}
func (c *checkpoint) item(o object, t *time.Time, b *model.Batch) {
	typ, id := str(o["type"]), str(o["id"])
	c.LastReasoning = nil
	if id == "" {
		return
	}
	if c.Seen == nil {
		c.Seen = map[string]int{}
	}
	if c.Tools == nil {
		c.Tools = map[string]model.ToolCall{}
	}
	value := text(o["content"])
	kind := model.ItemKind("")
	switch typ {
	case "UserMessage":
		kind = model.ItemUserMessage
	case "AgentMessage":
		kind = model.ItemAssistantMessage
	case "Reasoning":
		kind = model.ItemReasoning
		value = text(o["summary_text"])
		if value == "" {
			value = text(o["raw_content"])
		}
	case "ContextCompaction":
		kind = model.ItemCompaction
		value = "Context compacted"
	}
	if kind != "" {
		if _, ok := c.Seen[id]; ok {
			return
		}
		raw := int64(len(value))
		if kind == model.ItemReasoning {
			raw += int64(len(str(o["encrypted_content"])))
		}
		c.Seen[id] = c.add(kind, value, raw, t, b)
		if kind == model.ItemReasoning {
			v := b.Items[len(b.Items)-1]
			c.LastReasoning = &v
		}
		return
	}
	switch typ {
	case "CommandExecution", "McpToolCall", "FileChange", "WebSearch", "CollabAgentToolCall":
	default:
		return
	}
	call, exists := c.Tools[id]
	if !exists {
		args := compact(o["arguments"])
		name := typ
		if typ == "CommandExecution" {
			name = "command"
			args = compact(o["command"])
		}
		if typ == "McpToolCall" {
			name = str(o["server"]) + "/" + str(o["tool"])
		}
		if typ == "FileChange" {
			args = compact(o["changes"])
		}
		seq := c.add(model.ItemToolCall, toolText(name+" "+args), int64(len(name+" "+args)), t, b)
		call = model.ToolCall{Session: c.Session.Key, TurnSeq: c.Turn.Seq, ItemSeq: seq, NativeID: ptr(id), Name: name}
		if args != "" {
			call.ArgSummary = ptr(strings.ToValidUTF8(args[:min(512, len(args))], ""))
		}
	}
	status := strings.ToLower(str(o["status"]))
	finished := status == "completed" || status == "success" || status == "failed" || status == "error" || status == "declined"
	if finished && call.ResultItemSeq == nil {
		value = str(o["aggregated_output"])
		if value == "" {
			value = str(o["stdout"])
		}
		if value == "" {
			value = text(o["result"])
			if value == "" {
				value = compact(o["result"])
			}
		}
		value += str(o["stderr"])
		seq := c.add(model.ItemToolResult, toolText(value), int64(len(value)), t, b)
		call.ResultItemSeq = &seq
		ok := status == "completed" || status == "success"
		var code int
		if json.Unmarshal(o["exit_code"], &code) == nil {
			ok = ok && code == 0
		}
		call.OK = &ok
		d := obj(o["duration"])
		var secs, nanos int64
		if json.Unmarshal(d["secs"], &secs) == nil {
			_ = json.Unmarshal(d["nanos"], &nanos)
			duration := time.Duration(secs)*time.Second + time.Duration(nanos)
			call.Duration = &duration
		}
	}
	c.Tools[id] = call
	b.ToolCalls = append(b.ToolCalls, call)
}
func number(o object, key string) *int64 {
	var n *int64
	if json.Unmarshal(o[key], &n) != nil {
		return nil
	}
	return n
}
func (c *checkpoint) usage(o object, total json.RawMessage, id string, ordinal json.RawMessage, b *model.Batch) {
	if c.Turns == 0 || len(o) == 0 {
		return
	}
	canonical := ""
	if fields := obj(total); len(fields) > 0 {
		data, _ := json.Marshal(fields)
		canonical = string(data)
	}
	if canonical != "" && canonical != "null" {
		if canonical == c.LastTotal {
			return
		}
		c.LastTotal = canonical
	}
	if id == "" {
		id = string(ordinal)
		if id == "" || id == "null" {
			return
		}
		id = "ordinal:" + id
	}
	b.Usage = append(b.Usage, model.Usage{Session: c.Session.Key, TurnSeq: c.Turn.Seq, Key: id, InputTokens: number(o, "input_tokens"), OutputTokens: number(o, "output_tokens"), CacheRead: number(o, "cached_input_tokens"), CacheWrite: number(o, "cache_write_input_tokens")})
}

// Only tool text is bounded; prompts, answers and reasoning remain complete.
func toolText(value string) string {
	if len(value) > 64<<10 {
		return strings.ToValidUTF8(value[:64<<10], "")
	}
	return value
}
