package assemble

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"asx/internal/model"
)

type Tokens struct {
	Input, Output, CacheRead, CacheWrite *int64
}

type Recorder struct {
	Session model.Session
	Settled bool           `json:",omitempty"`
	Turns   map[int]*Turn  `json:",omitempty"`
	IDs     map[string]int `json:",omitempty"`
	Count   int
	Current int
	out     model.Batch
	changed map[int]model.Turn
	meta    bool
}

func NewRecorder(key model.SessionKey) Recorder {
	return Recorder{Session: model.Session{Key: key}, Current: -1}
}

func (r *Recorder) Consistent() bool {
	if r.Count < 0 || r.Current < -1 || r.Current >= r.Count {
		return false
	}
	if r.Current >= 0 && r.Turns[r.Current] == nil {
		return false
	}
	for seq, t := range r.Turns {
		if t == nil || t.Turn.Seq != seq || seq >= r.Count || t.Turn.Session != r.Session.Key || t.NextItem < 0 || t.Pending == nil {
			return false
		}
	}
	for id, seq := range r.IDs {
		t := r.Turns[seq]
		if t == nil || t.Turn.NativeID == nil || *t.Turn.NativeID != id {
			return false
		}
	}
	return true
}

func (r *Recorder) SetCwd(dir string) bool {
	switch {
	case dir == "":
		return true
	case r.Session.Cwd == nil:
		r.Session.Cwd = &dir
		r.meta = true
		return true
	}
	return *r.Session.Cwd == dir
}

func (r *Recorder) SetParent(id string) {
	if id != "" && r.Session.ParentID == nil {
		r.Session.ParentID = &id
		r.meta = true
	}
}

func (r *Recorder) SetBranch(v string)  { r.setLatest(&r.Session.Branch, v) }
func (r *Recorder) SetRepo(v string)    { r.setLatest(&r.Session.Repo, v) }
func (r *Recorder) SetVersion(v string) { r.setLatest(&r.Session.AgentVersion, v) }

func (r *Recorder) setLatest(field **string, v string) {
	if v != "" && (*field == nil || **field != v) {
		*field = &v
		r.meta = true
	}
}

type Meta struct {
	Cwd, Parent, Branch, Repo, Version string
}

func (r *Recorder) Describe(m Meta) {
	for field, v := range map[**string]string{&r.Session.Cwd: m.Cwd, &r.Session.ParentID: m.Parent, &r.Session.Branch: m.Branch, &r.Session.Repo: m.Repo, &r.Session.AgentVersion: m.Version} {
		if v == "" {
			*field = nil
		} else {
			*field = &v
		}
	}
	r.meta = true
}

func (r *Recorder) SetKey(nativeID string) {
	if nativeID == r.Session.Key.NativeID {
		return
	}
	if r.Count > 0 {
		panic(fmt.Sprintf("assemble: session %v already has turns and cannot become %q", r.Session.Key, nativeID))
	}
	r.Session.Key.NativeID = nativeID
}

func (r *Recorder) Settle() { r.Settled = true }

func (r *Recorder) Seen(at *time.Time) { r.note(at) }

func (r *Recorder) Next(at *time.Time, nativeID string) int {
	if r.Active() {
		r.Finish(r.Current, model.TurnUnknown, nil)
	}
	t := model.Turn{StartedAt: at, End: model.TurnOpen}
	if nativeID != "" {
		t.NativeID = &nativeID
	}
	return r.replace(t)
}

func (r *Recorder) Open(at *time.Time) int {
	if !r.Active() {
		r.replace(model.Turn{End: model.TurnOpen})
	}
	r.note(at)
	return r.Current
}

func (r *Recorder) replace(t model.Turn) int {
	prev := r.Current
	seq := r.begin(t)
	if prev >= 0 && !r.registered(prev) {
		delete(r.Turns, prev)
	}
	return seq
}

func (r *Recorder) registered(seq int) bool {
	t := r.Turns[seq]
	if t == nil || t.Turn.NativeID == nil {
		return false
	}
	owner, ok := r.IDs[*t.Turn.NativeID]
	return ok && owner == seq
}

func (r *Recorder) Ensure(id string, at *time.Time) (seq int, created bool) {
	if seq, ok := r.IDs[id]; ok {
		r.Current = seq
		return seq, false
	}
	seq = r.begin(model.Turn{NativeID: &id, StartedAt: at, End: model.TurnOpen})
	if r.IDs == nil {
		r.IDs = map[string]int{}
	}
	r.IDs[id] = seq
	return seq, true
}

func (r *Recorder) Begin(at *time.Time, nativeID string) int {
	t := model.Turn{StartedAt: at, End: model.TurnOpen}
	if nativeID != "" {
		t.NativeID = &nativeID
	}
	return r.begin(t)
}

func (r *Recorder) begin(t model.Turn) int {
	t.Session, t.Seq = r.Session.Key, r.Count
	r.Count++
	if r.Turns == nil {
		r.Turns = map[int]*Turn{}
	}
	turn := newTurn(t)
	r.Turns[t.Seq] = &turn
	r.Current = t.Seq
	r.mark(&turn)
	r.note(t.StartedAt)
	return t.Seq
}

func (r *Recorder) Find(id string) (int, bool) { seq, ok := r.IDs[id]; return seq, ok }

func (r *Recorder) Has(seq int) bool { return r.Turns[seq] != nil }

func (r *Recorder) Active() bool {
	t := r.Turns[r.Current]
	return t != nil && t.Turn.End == model.TurnOpen
}

func (r *Recorder) Finish(seq int, end model.TurnEnd, at *time.Time) {
	t := r.turn(seq)
	if endRank(end) <= endRank(t.Turn.End) || endRank(t.Turn.End) == terminal {
		return
	}
	t.Turn.End = end
	if at != nil {
		t.Turn.EndedAt = at
	}
	r.mark(t)
	r.note(at)
}

const terminal = 2

func endRank(e model.TurnEnd) int {
	switch e {
	case model.TurnOpen:
		return 0
	case model.TurnUnknown:
		return 1
	}
	return terminal
}

func (r *Recorder) SetModel(seq int, name string) {
	t := r.turn(seq)
	if name != "" && (t.Turn.Model == nil || *t.Turn.Model != name) {
		t.Turn.Model = &name
		r.mark(t)
	}
}

func (r *Recorder) NameTurn(seq int, nativeID string) {
	t := r.turn(seq)
	if nativeID != "" && t.Turn.NativeID == nil {
		t.Turn.NativeID = &nativeID
		r.mark(t)
	}
}

func (r *Recorder) Add(seq int, kind model.ItemKind, text string, hidden int64, at *time.Time) int {
	if kind == model.ItemToolCall || kind == model.ItemToolResult {
		panic(fmt.Sprintf("assemble: %s items are recorded with ToolCall and ToolResult", kind))
	}
	t := r.turn(seq)
	return r.item(t, newItem(t.Turn, t.NextItem, kind, text, hidden, at))
}

func (r *Recorder) Replace(seq, itemSeq int, kind model.ItemKind, text string, hidden int64, at *time.Time) {
	t := r.turn(seq)
	if kind == model.ItemToolCall || kind == model.ItemToolResult || itemSeq < 0 || itemSeq >= t.NextItem {
		panic(fmt.Sprintf("assemble: cannot replace item %d/%d with a %s item", seq, itemSeq, kind))
	}
	r.out.Items = append(r.out.Items, newItem(t.Turn, itemSeq, kind, text, hidden, at))
	r.note(at)
}

func (r *Recorder) ToolCall(seq int, id, name, args string, at *time.Time) int {
	t := r.turn(seq)
	item := newItem(t.Turn, t.NextItem, model.ItemToolCall, callText(name, args), 0, at)
	item.Call = callOf(id, name, args)
	itemSeq := r.item(t, item)
	t.await(id, itemSeq)
	return itemSeq
}

func (r *Recorder) ToolResult(seq int, id, text string, ok bool, duration *time.Duration, at *time.Time) int {
	t := r.turn(seq)
	item := newItem(t.Turn, t.NextItem, model.ItemToolResult, text, 0, at)
	if call, pending := t.Pending[id]; pending && id != "" {
		delete(t.Pending, id)
		item.Result = &model.Result{CallSeq: call, OK: &ok, Duration: duration}
	}
	return r.item(t, item)
}

func (r *Recorder) Awaits(seq int, id string) bool { return r.turn(seq).awaits(id) }

func (r *Recorder) item(t *Turn, item model.Item) int {
	t.NextItem++
	r.out.Items = append(r.out.Items, item)
	r.note(item.At)
	return item.Seq
}

func (r *Recorder) Attacher(seq, itemSeq int) *Attacher {
	r.turn(seq)
	return &Attacher{Session: r.Session.Key, TurnSeq: seq, ItemSeq: itemSeq, batch: &r.out}
}

func (r *Recorder) Usage(seq int, key string, t Tokens) {
	r.turn(seq)
	r.out.Usage = append(r.out.Usage, model.Usage{Session: r.Session.Key, TurnSeq: seq, Key: key, InputTokens: t.Input, OutputTokens: t.Output, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite})
}

func (r *Recorder) Title(text string) { r.TitleOf(r.Session.Key.NativeID, text) }

func (r *Recorder) TitleOf(nativeID, text string) {
	key := model.SessionKey{Agent: r.Session.Key.Agent, NativeID: nativeID}
	r.out.Titles = append(r.out.Titles, model.SessionTitle{Session: key, Title: text})
}

func (r *Recorder) Diagnose(key string, code model.DiagnosticCode, message string) {
	r.out.Diagnostics = append(r.out.Diagnostics, model.Diagnostic{Key: key, Code: code, Message: message})
}

func (r *Recorder) DiagnoseAttachment(key string, err error) {
	r.out.Diagnostics = append(r.out.Diagnostics, AttachmentDiagnostic(key, err))
}

func UnknownKey(kind string) string { return "kind:" + kind }

func (r *Recorder) Unknown(kind string) {
	key := UnknownKey(kind)
	for _, d := range r.out.Diagnostics {
		if d.Key == key {
			return
		}
	}
	r.Diagnose(key, model.DiagnosticUnknownRecord, fmt.Sprintf("record kind %q is not handled", kind))
}

func (r *Recorder) Flush() model.Batch {
	b := r.out
	for _, seq := range slices.Sorted(maps.Keys(r.changed)) {
		b.Turns = append(b.Turns, r.changed[seq])
	}
	if len(b.Turns)+len(b.Items)+len(b.Usage)+len(b.Attachments) > 0 || (r.meta && r.Count > 0) {
		b.Sessions = []model.Session{r.Session}
	}
	r.out, r.changed, r.meta = model.Batch{}, nil, false
	return b
}

func (r *Recorder) turn(seq int) *Turn {
	t := r.Turns[seq]
	if t == nil {
		panic(fmt.Sprintf("assemble: turn %d is not open to records", seq))
	}
	return t
}

func (r *Recorder) mark(t *Turn) {
	if r.changed == nil {
		r.changed = map[int]model.Turn{}
	}
	r.changed[t.Turn.Seq] = t.Turn
}

func (r *Recorder) note(at *time.Time) {
	if at == nil {
		return
	}
	if r.Session.StartedAt == nil || at.Before(*r.Session.StartedAt) {
		r.Session.StartedAt = at
		r.meta = true
	}
	if r.Session.LastActiveAt == nil || at.After(*r.Session.LastActiveAt) {
		r.Session.LastActiveAt = at
		r.meta = true
	}
}
