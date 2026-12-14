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

func callText(name, args string) string { return name + " " + args }

func CompactJSON(raw []byte) string {
	var out bytes.Buffer
	if json.Compact(&out, raw) != nil {
		return ""
	}
	return out.String()
}

func newItem(turn model.Turn, seq int, kind model.ItemKind, text string, hidden int64, at *time.Time) model.Item {
	item := model.Item{Session: turn.Session, TurnSeq: turn.Seq, Seq: seq, Kind: kind, Bytes: int64(len(text)) + hidden, At: at}
	if kind == model.ItemToolCall || kind == model.ItemToolResult {
		text = bounded(text, ToolTextLimit)
	}
	if text != "" || kind == model.ItemUserMessage {
		item.Text = &text
	}
	return item
}

func callOf(id, name, args string) *model.Call {
	call := &model.Call{Name: name}
	if args != "" {
		call.Args = new(bounded(args, ArgSummaryLimit))
	}
	if id != "" {
		call.NativeID = &id
	}
	return call
}

type Turn struct {
	Turn     model.Turn
	NextItem int
	Pending  map[string]int
}

func newTurn(t model.Turn) Turn { return Turn{Turn: t, Pending: map[string]int{}} }

func (t *Turn) await(id string, itemSeq int) {
	if id != "" {
		t.Pending[id] = itemSeq
	}
}

func (t *Turn) awaits(id string) bool { _, ok := t.Pending[id]; return ok }

func Time(s string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	t = t.UTC().Truncate(time.Millisecond)
	return &t
}

func Millis(ms int64) *time.Time {
	if ms <= 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return &t
}
