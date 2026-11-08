// Package memstore is an in-memory store.Store: the reference semantics for
// storetest and the store used by engine and provider tests.
package memstore

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/textindex"
)

type turnPK struct {
	S   model.SessionKey
	Seq int
}

type itemPK struct {
	S       model.SessionKey
	TurnSeq int
	Seq     int
}

type usagePK struct {
	S   model.SessionKey
	Key string
}

type diagPK struct {
	Src model.SourceRef
	Key string
}

type row[T any] struct {
	src model.SourceRef
	v   T
}

type Store struct {
	mu       sync.Mutex
	sources  map[model.SourceRef]store.SourceState
	sessions map[model.SessionKey]row[model.Session]
	turns    map[turnPK]row[model.Turn]
	items    map[itemPK]row[model.Item]
	tools    map[itemPK]row[model.ToolCall]
	usage    map[usagePK]row[model.Usage]
	titles   map[model.SessionKey]row[model.SessionTitle]
	diags    map[diagPK]model.Diagnostic
}

var _ store.Store = (*Store)(nil)

func New() *Store {
	return &Store{
		sources:  map[model.SourceRef]store.SourceState{},
		sessions: map[model.SessionKey]row[model.Session]{},
		turns:    map[turnPK]row[model.Turn]{},
		items:    map[itemPK]row[model.Item]{},
		tools:    map[itemPK]row[model.ToolCall]{},
		usage:    map[usagePK]row[model.Usage]{},
		titles:   map[model.SessionKey]row[model.SessionTitle]{},
		diags:    map[diagPK]model.Diagnostic{},
	}
}

func (s *Store) Close() error { return nil }

// Apply copies everything it stores; a cancelled ctx writes nothing.
func (s *Store) Apply(ctx context.Context, st store.SourceState, b model.Batch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b = cloneBatch(b)
	st = cloneState(st)
	src := st.Ref
	for _, v := range b.Sessions {
		s.sessions[v.Key] = row[model.Session]{src, v}
	}
	for _, v := range b.Turns {
		s.turns[turnPK{v.Session, v.Seq}] = row[model.Turn]{src, v}
	}
	for _, v := range b.Items {
		s.items[itemPK{v.Session, v.TurnSeq, v.Seq}] = row[model.Item]{src, v}
	}
	for _, v := range b.ToolCalls {
		s.tools[itemPK{v.Session, v.TurnSeq, v.ItemSeq}] = row[model.ToolCall]{src, v}
	}
	for _, v := range b.Usage {
		s.usage[usagePK{v.Session, v.Key}] = row[model.Usage]{src, v}
	}
	for _, v := range b.Titles {
		s.titles[v.Session] = row[model.SessionTitle]{src, v}
	}
	for _, v := range b.Diagnostics {
		k := diagPK{src, v.Key}
		if _, ok := s.diags[k]; !ok {
			v.Source = src
			s.diags[k] = v
		}
	}
	st.LastError = nil
	s.sources[src] = st
	return nil
}

func (s *Store) ResetSource(ctx context.Context, ref model.SourceRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	deleteFrom(s.sessions, ref)
	deleteFrom(s.turns, ref)
	deleteFrom(s.items, ref)
	deleteFrom(s.tools, ref)
	deleteFrom(s.usage, ref)
	deleteFrom(s.titles, ref)
	for k := range s.diags {
		if k.Src == ref {
			delete(s.diags, k)
		}
	}
	delete(s.sources, ref)
	return nil
}

func deleteFrom[K comparable, T any](m map[K]row[T], ref model.SourceRef) {
	for k, r := range m {
		if r.src == ref {
			delete(m, k)
		}
	}
}

func (s *Store) MarkSourceError(ctx context.Context, ref model.SourceRef, msg string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.sources[ref]
	if !ok {
		st = store.SourceState{Ref: ref}
	}
	st.LastError = &msg
	s.sources[ref] = st
	return nil
}

func (s *Store) SourceState(_ context.Context, ref model.SourceRef) (store.SourceState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.sources[ref]
	return cloneState(st), ok, nil
}

func (s *Store) ListSources(context.Context) ([]store.SourceState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]store.SourceState, 0, len(s.sources))
	for _, st := range s.sources {
		out = append(out, cloneState(st))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref.Path < out[j].Ref.Path })
	return out, nil
}

func (s *Store) ListSessions(_ context.Context, f store.SessionFilter) ([]store.SessionSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []store.SessionSummary
	for _, r := range s.sessions {
		if !s.matches(r.v, f) {
			continue
		}
		n := 0
		for k := range s.turns {
			if k.S == r.v.Key {
				n++
			}
		}
		out = append(out, store.SessionSummary{Session: cloneSession(r.v), Title: s.title(r.v.Key), TurnCount: n})
	}
	sort.Slice(out, func(i, j int) bool { return newer(out[i].Session, out[j].Session) })
	if f.Offset > 0 {
		out = out[min(f.Offset, len(out)):]
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

// title returns a copy of the session's title, if any.
func (s *Store) title(k model.SessionKey) *string {
	if r, ok := s.titles[k]; ok {
		t := r.v.Title
		return &t
	}
	return nil
}

// matches implements store.SessionFilter; Owners, Teams and Scope are
// server-side and ignored here.
func (s *Store) matches(v model.Session, f store.SessionFilter) bool {
	if len(f.Agents) > 0 {
		ok := false
		for _, a := range f.Agents {
			ok = ok || a == v.Key.Agent
		}
		if !ok {
			return false
		}
	}
	if f.RepoID != nil && (v.RepoID == nil || *v.RepoID != *f.RepoID) {
		return false
	}
	if f.Branch != nil && (v.Branch == nil || *v.Branch != *f.Branch) {
		return false
	}
	if f.Subagent != nil && (v.ParentID != nil) != *f.Subagent {
		return false
	}
	if len(f.Models) > 0 {
		found := false
		for k, r := range s.turns {
			if k.S == v.Key && r.v.Model != nil {
				for _, m := range f.Models {
					found = found || m == *r.v.Model
				}
			}
		}
		if !found {
			return false
		}
	}
	if f.Since != nil && (v.LastActiveAt == nil || v.LastActiveAt.Before(*f.Since)) {
		return false
	}
	if f.Until != nil && (v.LastActiveAt == nil || !v.LastActiveAt.Before(*f.Until)) {
		return false
	}
	return true
}

// newer orders by last activity descending, unknown last, then by key.
func newer(a, b model.Session) bool {
	switch {
	case a.LastActiveAt != nil && b.LastActiveAt != nil && !a.LastActiveAt.Equal(*b.LastActiveAt):
		return a.LastActiveAt.After(*b.LastActiveAt)
	case (a.LastActiveAt == nil) != (b.LastActiveAt == nil):
		return a.LastActiveAt != nil
	}
	if a.Key.Agent != b.Key.Agent {
		return a.Key.Agent < b.Key.Agent
	}
	return a.Key.NativeID < b.Key.NativeID
}

func (s *Store) GetSession(_ context.Context, key model.SessionKey) (store.SessionDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.sessions[key]
	if !ok {
		return store.SessionDetail{}, fmt.Errorf("memstore: session %v: %w", key, store.ErrNotFound)
	}
	d := store.SessionDetail{Session: r.v, Title: s.title(key)}
	for k, r := range s.turns {
		if k.S == key {
			d.Turns = append(d.Turns, r.v)
		}
	}
	for k, r := range s.items {
		if k.S == key {
			d.Items = append(d.Items, r.v)
		}
	}
	for k, r := range s.tools {
		if k.S == key {
			d.ToolCalls = append(d.ToolCalls, r.v)
		}
	}
	for k, r := range s.usage {
		if k.S == key {
			d.Usage = append(d.Usage, r.v)
		}
	}
	sort.Slice(d.Turns, func(i, j int) bool { return d.Turns[i].Seq < d.Turns[j].Seq })
	sort.Slice(d.Items, func(i, j int) bool {
		return lessItem(d.Items[i].TurnSeq, d.Items[i].Seq, d.Items[j].TurnSeq, d.Items[j].Seq)
	})
	sort.Slice(d.ToolCalls, func(i, j int) bool {
		return lessItem(d.ToolCalls[i].TurnSeq, d.ToolCalls[i].ItemSeq, d.ToolCalls[j].TurnSeq, d.ToolCalls[j].ItemSeq)
	})
	sort.Slice(d.Usage, func(i, j int) bool {
		if d.Usage[i].TurnSeq != d.Usage[j].TurnSeq {
			return d.Usage[i].TurnSeq < d.Usage[j].TurnSeq
		}
		return d.Usage[i].Key < d.Usage[j].Key
	})
	c := cloneBatch(model.Batch{Sessions: []model.Session{d.Session}, Turns: d.Turns, Items: d.Items, ToolCalls: d.ToolCalls, Usage: d.Usage})
	return store.SessionDetail{Session: c.Sessions[0], Title: d.Title, Turns: c.Turns, Items: c.Items, ToolCalls: c.ToolCalls, Usage: c.Usage}, nil
}

func lessItem(t1, s1, t2, s2 int) bool {
	if t1 != t2 {
		return t1 < t2
	}
	return s1 < s2
}

func (s *Store) Diagnostics(_ context.Context, limit int) ([]model.Diagnostic, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Diagnostic, 0, len(s.diags))
	for _, d := range s.diags {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		if out[i].Source.Path != out[j].Source.Path {
			return out[i].Source.Path < out[j].Source.Path
		}
		return out[i].Key < out[j].Key
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Search is the reference implementation of store.SearchQuery.
func (s *Store) Search(_ context.Context, q store.SearchQuery) (store.SearchPage, error) {
	offset, err := decodeCursor(q.Cursor)
	if err != nil {
		return store.SearchPage{}, err
	}
	groups := textindex.Query(q.Text)
	if len(groups) == 0 {
		return store.SearchPage{}, nil
	}
	fields := q.Fields
	if len(fields) == 0 {
		fields = store.DefaultSearchFields
	}
	want := map[store.SearchField]bool{}
	for _, f := range fields {
		want[f] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	type hit struct {
		sess model.Session
		h    store.SearchHit
	}
	var hits []hit
	for _, r := range s.sessions {
		if !s.matches(r.v, q.Filter) {
			continue
		}
		if t, ok := s.titles[r.v.Key]; ok && want[store.FieldTitle] && textindex.Match(textindex.Tokens(t.v.Title), groups) {
			hits = append(hits, hit{r.v, store.SearchHit{Session: r.v.Key, Field: store.FieldTitle, Snippet: textindex.Snippet(t.v.Title, groups, snippetWidth)}})
		}
	}
	for _, r := range s.items {
		sess, ok := s.sessions[r.v.Session]
		f := store.FieldOf(r.v.Kind)
		if !ok || f == "" || !want[f] || r.v.Text == nil || !s.matches(sess.v, q.Filter) {
			continue
		}
		if textindex.Match(textindex.Tokens(*r.v.Text), groups) {
			hits = append(hits, hit{sess.v, store.SearchHit{Session: r.v.Session, Field: f, TurnSeq: cp(&r.v.TurnSeq), ItemSeq: cp(&r.v.Seq), Snippet: textindex.Snippet(*r.v.Text, groups, snippetWidth)}})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.sess.Key != b.sess.Key {
			return newer(a.sess, b.sess)
		}
		if (a.h.TurnSeq == nil) != (b.h.TurnSeq == nil) {
			return a.h.TurnSeq == nil // title hit first
		}
		if a.h.TurnSeq == nil {
			return false
		}
		return lessItem(*a.h.TurnSeq, *a.h.ItemSeq, *b.h.TurnSeq, *b.h.ItemSeq)
	})
	out := store.SearchPage{}
	if offset > len(hits) {
		offset = len(hits)
	}
	end := len(hits)
	if q.Limit > 0 && offset+q.Limit < end {
		end = offset + q.Limit
		out.Next = strconv.Itoa(end)
	}
	for _, h := range hits[offset:end] {
		out.Hits = append(out.Hits, h.h)
	}
	return out, nil
}

const snippetWidth = 120

var errBadCursor = errors.New("memstore: invalid search cursor")

func decodeCursor(c string) (int, error) {
	if c == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(c)
	if err != nil || n < 0 {
		return 0, errBadCursor
	}
	return n, nil
}

// Stats is the reference implementation of store.StatsQuery.
func (s *Store) Stats(_ context.Context, q store.StatsQuery) ([]store.StatsRow, error) {
	loc := q.Location
	if loc == nil {
		loc = time.UTC
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	type group struct {
		row      store.StatsRow
		sessions map[model.SessionKey]bool
	}
	groups := map[string]*group{}
	for k, tr := range s.turns {
		sess, ok := s.sessions[k.S]
		if !ok || !s.matches(sess.v, q.Filter) {
			continue
		}
		var key string
		switch q.GroupBy {
		case store.GroupAgent:
			key = string(k.S.Agent)
		case store.GroupModel:
			if tr.v.Model != nil {
				key = *tr.v.Model
			}
		case store.GroupRepo:
			if sess.v.RepoID != nil {
				key = *sess.v.RepoID
			}
		case store.GroupDay:
			if tr.v.StartedAt != nil {
				key = tr.v.StartedAt.In(loc).Format("2006-01-02")
			}
		default:
			return nil, fmt.Errorf("memstore: stats: unknown group %q", q.GroupBy)
		}
		g := groups[key]
		if g == nil {
			g = &group{row: store.StatsRow{Key: key}, sessions: map[model.SessionKey]bool{}}
			groups[key] = g
		}
		g.sessions[k.S] = true
		g.row.Turns++
		tokens, cost := false, false
		for uk, u := range s.usage {
			if uk.S != k.S || u.v.TurnSeq != k.Seq {
				continue
			}
			if u.v.InputTokens != nil {
				g.row.InputTokens += *u.v.InputTokens
				tokens = true
			}
			if u.v.OutputTokens != nil {
				g.row.OutputTokens += *u.v.OutputTokens
				tokens = true
			}
			if u.v.CostUSD != nil {
				g.row.CostUSD += *u.v.CostUSD
				cost = true
			}
		}
		if !tokens {
			g.row.UnknownTokens++
		}
		if !cost {
			g.row.UnknownCost++
		}
	}
	out := make([]store.StatsRow, 0, len(groups))
	for _, g := range groups {
		g.row.Sessions = len(g.sessions)
		out = append(out, g.row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// Copies keep the store's state independent of callers, like a real database.

func cp[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSession(v model.Session) model.Session {
	v.ParentID, v.Cwd, v.Repo, v.RepoID, v.Branch = cp(v.ParentID), cp(v.Cwd), cp(v.Repo), cp(v.RepoID), cp(v.Branch)
	v.AgentVersion, v.StartedAt, v.LastActiveAt = cp(v.AgentVersion), cp(v.StartedAt), cp(v.LastActiveAt)
	return v
}

func cloneState(st store.SourceState) store.SourceState {
	if st.Cursor != nil {
		st.Cursor = append(model.Cursor(nil), st.Cursor...)
	}
	st.LastError = cp(st.LastError)
	return st
}

func cloneBatch(b model.Batch) model.Batch {
	out := model.Batch{Diagnostics: append([]model.Diagnostic(nil), b.Diagnostics...)}
	for _, v := range b.Sessions {
		out.Sessions = append(out.Sessions, cloneSession(v))
	}
	for _, v := range b.Turns {
		v.NativeID, v.StartedAt, v.EndedAt, v.Model = cp(v.NativeID), cp(v.StartedAt), cp(v.EndedAt), cp(v.Model)
		out.Turns = append(out.Turns, v)
	}
	for _, v := range b.Items {
		v.Text, v.At = cp(v.Text), cp(v.At)
		out.Items = append(out.Items, v)
	}
	for _, v := range b.ToolCalls {
		v.NativeID, v.ArgSummary, v.ResultItemSeq = cp(v.NativeID), cp(v.ArgSummary), cp(v.ResultItemSeq)
		v.OK, v.Duration = cp(v.OK), cp(v.Duration)
		out.ToolCalls = append(out.ToolCalls, v)
	}
	for _, v := range b.Titles {
		v.UpdatedAt = cp(v.UpdatedAt)
		out.Titles = append(out.Titles, v)
	}
	for _, v := range b.Usage {
		v.InputTokens, v.OutputTokens, v.CacheRead, v.CacheWrite, v.CostUSD = cp(v.InputTokens), cp(v.OutputTokens), cp(v.CacheRead), cp(v.CacheWrite), cp(v.CostUSD)
		out.Usage = append(out.Usage, v)
	}
	return out
}
