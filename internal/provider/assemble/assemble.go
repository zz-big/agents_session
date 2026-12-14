package assemble

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"asx/internal/model"
)

const (
	ToolTextLimit   = 64 << 10
	ArgSummaryLimit = 512
)

func bounded(s string, limit int) string {
	if len(s) > limit {
		return strings.ToValidUTF8(s[:limit], "")
	}
	return s
}

func CallText(name, args string) string { return name + " " + args }

func CompactJSON(raw []byte) string {
	var out bytes.Buffer
	if json.Compact(&out, raw) != nil {
		return ""
	}
	return out.String()
}

func Item(turn model.Turn, seq int, kind model.ItemKind, text string, hidden int64, at *time.Time) model.Item {
	item := model.Item{Session: turn.Session, TurnSeq: turn.Seq, Seq: seq, Kind: kind, Bytes: int64(len(text)) + hidden, At: at}
	if kind == model.ItemToolCall || kind == model.ItemToolResult {
		text = bounded(text, ToolTextLimit)
	}
	if text != "" || kind == model.ItemUserMessage {
		item.Text = &text
	}
	return item
}

type Turn struct {
	Turn     model.Turn
	NextItem int
	Pending  map[string]model.ToolCall
	Seen     map[string]struct{} `json:",omitempty"`
}

func (t *Turn) MarkSeen(id string) {
	if t.Seen == nil {
		t.Seen = map[string]struct{}{}
	}
	t.Seen[id] = struct{}{}
}

func (t *Turn) HasSeen(id string) bool { _, ok := t.Seen[id]; return ok }

func NewTurn(t model.Turn) Turn { return Turn{Turn: t, Pending: map[string]model.ToolCall{}} }

func (t *Turn) Add(kind model.ItemKind, text string, hidden int64, at *time.Time, b *model.Batch) int {
	seq := t.NextItem
	t.NextItem++
	b.Items = append(b.Items, Item(t.Turn, seq, kind, text, hidden, at))
	return seq
}

func (t *Turn) Call(id, name, args string, itemSeq int, b *model.Batch) model.ToolCall {
	call := model.ToolCall{Session: t.Turn.Session, TurnSeq: t.Turn.Seq, ItemSeq: itemSeq, Name: name}
	if args != "" {
		summary := bounded(args, ArgSummaryLimit)
		call.ArgSummary = &summary
	}
	if id != "" {
		call.NativeID = &id
		if t.Pending == nil {
			t.Pending = map[string]model.ToolCall{}
		}
		t.Pending[id] = call
	}
	b.ToolCalls = append(b.ToolCalls, call)
	return call
}

func (t *Turn) ToolCall(id, name, args string, at *time.Time, b *model.Batch) int {
	seq := t.Add(model.ItemToolCall, CallText(name, args), 0, at, b)
	t.Call(id, name, args, seq, b)
	return seq
}

func (t *Turn) Attacher(item int, b *model.Batch) *Attacher {
	return &Attacher{Session: t.Turn.Session, TurnSeq: t.Turn.Seq, ItemSeq: item, Batch: b}
}

func (t *Turn) Awaits(id string) bool { _, ok := t.Pending[id]; return ok }

func (t *Turn) Result(id string, itemSeq int, ok bool, duration *time.Duration, b *model.Batch) bool {
	call, pending := t.Pending[id]
	if !pending {
		return false
	}
	delete(t.Pending, id)
	call.ResultItemSeq = &itemSeq
	call.OK = &ok
	call.Duration = duration
	b.ToolCalls = append(b.ToolCalls, call)
	return true
}

func Time(s string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	t = t.UTC().Truncate(time.Millisecond)
	return &t
}
