package export

import (
	"context"
	"errors"
	"time"

	"asx/internal/model"
	"asx/internal/store"
)

// Header is the metadata part of the portable JSON session document. CLI show
// uses the same conversions, but may select turns and collapse entry bodies.
// The wire names belong here; model and store types remain storage contracts.
type Header struct {
	Session Session `json:"session"`
	Turns   []Turn  `json:"turns"`
	Usage   []Usage `json:"usage"`
}
type Session struct {
	Agent        string     `json:"agent"`
	SessionID    string     `json:"session_id"`
	Title        *string    `json:"title"`
	ParentID     *string    `json:"parent_id"`
	Cwd          *string    `json:"cwd"`
	Repo         *string    `json:"repo"`
	RepoID       *string    `json:"repo_id"`
	Branch       *string    `json:"branch"`
	AgentVersion *string    `json:"agent_version"`
	StartedAt    *time.Time `json:"started_at"`
	LastActiveAt *time.Time `json:"last_active_at"`
}
type Turn struct {
	Seq       int        `json:"seq"`
	NativeID  *string    `json:"native_id"`
	StartedAt *time.Time `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	End       *string    `json:"end"`
	Model     *string    `json:"model"`
}
type Usage struct {
	TurnSeq      int      `json:"turn_seq"`
	Key          string   `json:"key"`
	InputTokens  *int64   `json:"input_tokens"`
	OutputTokens *int64   `json:"output_tokens"`
	CacheRead    *int64   `json:"cache_read"`
	CacheWrite   *int64   `json:"cache_write"`
	CostUSD      *float64 `json:"cost_usd"`
}
type Tool struct {
	NativeID      *string `json:"native_id"`
	Name          string  `json:"name"`
	ArgSummary    *string `json:"arg_summary"`
	ResultItemSeq *int    `json:"result_item_seq"`
	OK            *bool   `json:"ok"`
	DurationNS    *int64  `json:"duration_ns"`
}
type Entry struct {
	TurnSeq   int        `json:"turn_seq"`
	Seq       int        `json:"seq"`
	Kind      string     `json:"kind"`
	Text      *string    `json:"text"`
	Bytes     int64      `json:"bytes"`
	At        *time.Time `json:"at"`
	ToolCall  *Tool      `json:"tool_call"`
	Collapsed bool       `json:"collapsed,omitempty"`
}

func UTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
func Describe(d store.SessionDetail) Header {
	s := d.Session
	h := Header{Session: Session{Agent: string(s.Key.Agent), SessionID: s.Key.NativeID, Title: d.Title, ParentID: s.ParentID, Cwd: s.Cwd, Repo: s.Repo, RepoID: s.RepoID, Branch: s.Branch, AgentVersion: s.AgentVersion, StartedAt: UTC(s.StartedAt), LastActiveAt: UTC(s.LastActiveAt)}, Turns: []Turn{}, Usage: []Usage{}}
	for _, v := range d.Turns {
		var end *string
		if v.End != "" && v.End != model.TurnUnknown {
			s := string(v.End)
			end = &s
		}
		h.Turns = append(h.Turns, Turn{Seq: v.Seq, NativeID: v.NativeID, StartedAt: UTC(v.StartedAt), EndedAt: UTC(v.EndedAt), End: end, Model: v.Model})
	}
	for _, v := range d.Usage {
		h.Usage = append(h.Usage, Usage{TurnSeq: v.TurnSeq, Key: v.Key, InputTokens: v.InputTokens, OutputTokens: v.OutputTokens, CacheRead: v.CacheRead, CacheWrite: v.CacheWrite, CostUSD: v.CostUSD})
	}
	return h
}
func EntryOf(v model.Item, call *model.ToolCall) Entry {
	out := Entry{TurnSeq: v.TurnSeq, Seq: v.Seq, Kind: string(v.Kind), Text: v.Text, Bytes: v.Bytes, At: UTC(v.At)}
	if call != nil {
		var duration *int64
		if call.Duration != nil {
			v := int64(*call.Duration)
			duration = &v
		}
		out.ToolCall = &Tool{NativeID: call.NativeID, Name: call.Name, ArgSummary: call.ArgSummary, ResultItemSeq: call.ResultItemSeq, OK: call.OK, DurationNS: duration}
	}
	return out
}

// Entries joins only calls within this page, preserving (turn,item) order.
// Strings refer to the page's existing bodies, rather than copying them.
func Entries(page store.ItemPage) []Entry {
	type position struct{ turn, item int }
	calls := make(map[position]*model.ToolCall, len(page.ToolCalls))
	for i := range page.ToolCalls {
		v := &page.ToolCalls[i]
		calls[position{v.TurnSeq, v.ItemSeq}] = v
	}
	out := make([]Entry, 0, len(page.Items))
	for _, item := range page.Items {
		out = append(out, EntryOf(item, calls[position{item.TurnSeq, item.Seq}]))
	}
	return out
}

// Stop ends Walk early; Walk then returns nil.
var Stop = errors.New("export: stop")

// Walk calls fn for every entry of first and of the pages after it, in order.
// It checks ctx between entries and calls flush before reading each further
// page, so an output failure ends the walk instead of reading the rest of the
// session. Page reads, flush and fn errors are returned; Stop is not.
func Walk(ctx context.Context, q store.ItemQuery, first store.ItemPage,
	next func(context.Context, store.ItemQuery) (store.ItemPage, error),
	flush func() error, fn func(Entry) error) error {
	page := first
	for {
		for _, e := range Entries(page) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := fn(e); err != nil {
				if errors.Is(err, Stop) {
					return nil
				}
				return err
			}
		}
		if page.Next == "" {
			return nil
		}
		if err := flush(); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		q.Cursor = page.Next
		var err error
		if page, err = next(ctx, q); err != nil {
			return err
		}
	}
}
