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
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/repoid"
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
	LastReasoning *model.Item
	// PrevTotal is the last cumulative total seen in token_count, including
	// before this session's first turn (inherited history), so usage can follow
	// total growth: token_count occasionally omits a response's own event.
	PrevTotal *tokens
	// Records: a token_usage_record was seen, so it is the only usage stream.
	// token_count misses some responses; once totals diverge, deduplicating
	// the two streams by total counts later responses twice.
	Records bool
	// TurnSeqs maps every turn_id to its seq, and NextItem holds the next item
	// seq of turns other than the current one, so an item that completes after
	// the next turn started is filed under its own turn.
	TurnSeqs map[string]int
	NextItem map[int]int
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

func (c *checkpoint) open(id string, t *time.Time, b *model.Batch) {
	if c.Turn.NativeID != nil && *c.Turn.NativeID == id {
		return
	}
	if c.TurnSeqs == nil {
		c.TurnSeqs, c.NextItem = map[string]int{}, map[int]int{}
	}
	if c.Turns > 0 {
		c.NextItem[c.Turn.Seq] = c.Items
	}
	c.TurnSeqs[id] = c.Turns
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
		if c.Session.Repo != nil {
			if id, ok := repoid.Canonical(*c.Session.Repo); ok {
				c.Session.RepoID = &id
			}
		}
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
			// An end event for another turn must not end the current one.
			if c.Turns > 0 && (c.Turn.NativeID == nil || *c.Turn.NativeID == str(o["turn_id"])) {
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
			tid, when := str(o["turn_id"]), timestamp(o, "completed_at_ms", time.Millisecond, t)
			current := c.Turns > 0 && c.Turn.NativeID != nil && *c.Turn.NativeID == tid
			if seq, known := c.TurnSeqs[tid]; !current && known {
				c.late(tid, seq, obj(o["item"]), when, b)
				break
			}
			if !current {
				c.open(tid, t, b)
			}
			c.item(obj(o["item"]), when, b)
		case "token_count":
			if c.Records {
				break
			}
			c.tokenCount(obj(o["info"]), r.Ordinal, b)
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
		// Each record is one response with its own id; no total-based dedup.
		c.Records = true
		if key := str(o["response_id"]); c.Turns > 0 {
			if key == "" && len(r.Ordinal) > 0 && string(r.Ordinal) != "null" {
				key = "ordinal:" + string(r.Ordinal)
			}
			c.emitUsage(readTokens(obj(o["usage"])), key, b)
		}
	}
	if c.Turns > 0 {
		b.Sessions = []model.Session{c.Session}
	}
}

// late files an item of an earlier turn under that turn, continuing its item
// seqs, without disturbing the current turn's state.
func (c *checkpoint) late(tid string, seq int, item object, t *time.Time, b *model.Batch) {
	turn, items, seen, tools, reasoning := c.Turn, c.Items, c.Seen, c.Tools, c.LastReasoning
	c.Turn = model.Turn{Session: c.Session.Key, Seq: seq, NativeID: &tid}
	c.Items, c.Seen, c.Tools = c.NextItem[seq], map[string]int{}, map[string]model.ToolCall{}
	c.item(item, t, b)
	c.NextItem[seq] = c.Items
	c.Turn, c.Items, c.Seen, c.Tools, c.LastReasoning = turn, items, seen, tools, reasoning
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

type tokens struct{ In, Out, CacheRead, CacheWrite *int64 }

func readTokens(o object) tokens {
	return tokens{number(o, "input_tokens"), number(o, "output_tokens"), number(o, "cached_input_tokens"), number(o, "cache_write_input_tokens")}
}

func (t tokens) fields() [4]*int64 { return [4]*int64{t.In, t.Out, t.CacheRead, t.CacheWrite} }

func (t tokens) empty() bool {
	return t.In == nil && t.Out == nil && t.CacheRead == nil && t.CacheWrite == nil
}

// tokenCount handles one token_count event. A total equal to the previous one
// is a repeated notification. A total that grew is counted by its growth,
// which also covers a response whose own event is missing; the first total,
// or one that went down (reset), falls back to last_token_usage.
func (c *checkpoint) tokenCount(info object, ordinal json.RawMessage, b *model.Batch) {
	last := readTokens(obj(info["last_token_usage"]))
	var total *tokens
	if t := readTokens(obj(info["total_token_usage"])); !t.empty() {
		total = &t
	}
	prev := c.PrevTotal
	if total != nil {
		c.PrevTotal = total
	}
	if c.Turns == 0 {
		return
	}
	amount := last
	if total != nil && prev != nil {
		cur, old := total.fields(), prev.fields()
		same, grew := true, true
		var diff [4]*int64
		for i := range cur {
			switch {
			case cur[i] == nil || old[i] == nil:
				same = same && cur[i] == old[i]
				diff[i] = last.fields()[i]
			case *cur[i] < *old[i]:
				same, grew = false, false
			default:
				same = same && *cur[i] == *old[i]
				d := *cur[i] - *old[i]
				diff[i] = &d
			}
		}
		if same {
			return
		}
		if grew {
			amount = tokens{diff[0], diff[1], diff[2], diff[3]}
		}
	}
	if amount.empty() || len(ordinal) == 0 || string(ordinal) == "null" {
		return
	}
	c.emitUsage(amount, "ordinal:"+string(ordinal), b)
}

func (c *checkpoint) emitUsage(t tokens, key string, b *model.Batch) {
	if t.empty() || key == "" {
		return
	}
	b.Usage = append(b.Usage, model.Usage{Session: c.Session.Key, TurnSeq: c.Turn.Seq, Key: key, InputTokens: t.In, OutputTokens: t.Out, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite})
}

// Only tool text is bounded; prompts, answers and reasoning remain complete.
func toolText(value string) string {
	if len(value) > 64<<10 {
		return strings.ToValidUTF8(value[:64<<10], "")
	}
	return value
}
