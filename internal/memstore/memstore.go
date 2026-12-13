package memstore

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"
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
	attach   map[store.AttachmentKey]row[model.Attachment]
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
		attach:   map[store.AttachmentKey]row[model.Attachment]{},
		usage:    map[usagePK]row[model.Usage]{},
		titles:   map[model.SessionKey]row[model.SessionTitle]{},
		diags:    map[diagPK]model.Diagnostic{},
	}
}

func (s *Store) Close() error { return nil }

func (s *Store) Apply(ctx context.Context, st store.SourceState, b model.Batch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apply(st, b)
	return nil
}

func (s *Store) Replace(ctx context.Context, st store.SourceState, b model.Batch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reset(st.Ref)
	s.apply(st, b)
	return nil
}

func (s *Store) apply(st store.SourceState, b model.Batch) {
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
	for _, v := range b.Attachments {
		s.attach[store.KeyOf(v)] = row[model.Attachment]{src, v}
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
}

func (s *Store) ResetSource(ctx context.Context, ref model.SourceRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reset(ref)
	return nil
}

func (s *Store) reset(ref model.SourceRef) {
	deleteFrom(s.sessions, ref)
	deleteFrom(s.turns, ref)
	deleteFrom(s.items, ref)
	deleteFrom(s.tools, ref)
	deleteFrom(s.attach, ref)
	deleteFrom(s.usage, ref)
	deleteFrom(s.titles, ref)
	for k := range s.diags {
		if k.Src == ref {
			delete(s.diags, k)
		}
	}
	delete(s.sources, ref)
}

func refLess(a, b model.SourceRef) bool {
	if a.Path != b.Path {
		return a.Path < b.Path
	}
	if a.Unit != b.Unit {
		return a.Unit < b.Unit
	}
	return a.Agent < b.Agent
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
	sort.Slice(out, func(i, j int) bool { return refLess(out[i].Ref, out[j].Ref) })
	return out, nil
}

func (s *Store) Counts(context.Context) (store.Counts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := store.Counts{Sources: len(s.sources), Sessions: len(s.sessions), Diagnostics: len(s.diags)}
	for _, st := range s.sources {
		if st.LastError != nil {
			c.SourcesWithErrors++
		}
	}
	return c, nil
}

func (s *Store) SourceErrors(_ context.Context, limit int) ([]store.SourceError, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []store.SourceError
	for _, st := range s.sources {
		if st.LastError != nil {
			out = append(out, store.SourceError{Ref: st.Ref, Error: *st.LastError})
		}
	}
	sort.Slice(out, func(i, j int) bool { return refLess(out[i].Ref, out[j].Ref) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

type sessionPos struct {
	Unknown bool   `json:"u"`
	At      int64  `json:"t"`
	Agent   string `json:"a"`
	ID      string `json:"i"`
}

func posOf(v model.Session) sessionPos {
	p := sessionPos{Unknown: v.LastActiveAt == nil, Agent: string(v.Key.Agent), ID: v.Key.NativeID}
	if v.LastActiveAt != nil {
		p.At = v.LastActiveAt.UnixNano()
	}
	return p
}

func (p sessionPos) session() model.Session {
	v := model.Session{Key: model.SessionKey{Agent: model.Agent(p.Agent), NativeID: p.ID}}
	if !p.Unknown {
		t := time.Unix(0, p.At)
		v.LastActiveAt = &t
	}
	return v
}

func (s *Store) ListSessions(_ context.Context, q store.SessionQuery) (store.SessionPage, error) {
	var after *sessionPos
	if q.Cursor != "" {
		after = &sessionPos{}
		if err := store.DecodeCursor(q, q.Cursor, after); err != nil {
			return store.SessionPage{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []model.Session
	for _, r := range s.sessions {
		if s.matches(r.v, q.Filter) && (after == nil || newer(after.session(), r.v)) {
			all = append(all, r.v)
		}
	}
	sort.Slice(all, func(i, j int) bool { return newer(all[i], all[j]) })
	var out store.SessionPage
	if n := store.PageSize(q.Limit); len(all) > n {
		all = all[:n]
		out.Next = store.EncodeCursor(q, posOf(all[n-1]))
	}
	for _, v := range all {
		n := 0
		for k := range s.turns {
			if k.S == v.Key {
				n++
			}
		}
		out.Sessions = append(out.Sessions, store.SessionSummary{Session: cloneSession(v), Title: s.title(v.Key), TurnCount: n})
	}
	return out, nil
}

func (s *Store) title(k model.SessionKey) *string {
	if r, ok := s.titles[k]; ok {
		t := r.v.Title
		return &t
	}
	return nil
}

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
	if f.CwdUnder != nil {
		path := filepath.Clean(*f.CwdUnder)
		if v.Cwd == nil || (path != "/" && *v.Cwd != path && !strings.HasPrefix(*v.Cwd, path+"/")) {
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
	for k, r := range s.usage {
		if k.S == key {
			d.Usage = append(d.Usage, r.v)
		}
	}
	sort.Slice(d.Turns, func(i, j int) bool { return d.Turns[i].Seq < d.Turns[j].Seq })
	sort.Slice(d.Usage, func(i, j int) bool {
		if d.Usage[i].TurnSeq != d.Usage[j].TurnSeq {
			return d.Usage[i].TurnSeq < d.Usage[j].TurnSeq
		}
		return d.Usage[i].Key < d.Usage[j].Key
	})
	c := cloneBatch(model.Batch{Sessions: []model.Session{d.Session}, Turns: d.Turns, Usage: d.Usage})
	return store.SessionDetail{Session: c.Sessions[0], Title: d.Title, Turns: c.Turns, Usage: c.Usage}, nil
}

type itemPos struct {
	Turn int `json:"t"`
	Seq  int `json:"s"`
}

func (p itemPos) less(o itemPos) bool { return lessItem(p.Turn, p.Seq, o.Turn, o.Seq) }

func (s *Store) ListItems(_ context.Context, q store.ItemQuery) (store.ItemPage, error) {
	from := itemPos{q.FromTurn, math.MinInt}
	if q.Cursor != "" {
		if err := store.DecodeCursor(q, q.Cursor, &from); err != nil {
			return store.ItemPage{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var items []model.Item
	for k, r := range s.items {
		if k.S == q.Session && from.less(itemPos{k.TurnSeq, k.Seq}) && (len(q.Kinds) == 0 || slices.Contains(q.Kinds, r.v.Kind)) {
			items = append(items, r.v)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return lessItem(items[i].TurnSeq, items[i].Seq, items[j].TurnSeq, items[j].Seq)
	})
	var out store.ItemPage
	limit, size, n := store.PageSize(q.Limit), 0, 0
	for ; n < len(items); n++ {
		text := 0
		if items[n].Text != nil {
			text = len(*items[n].Text)
		}
		if n == limit || (n > 0 && size+text > store.MaxItemPageBytes) {
			break
		}
		size += text
	}
	to := itemPos{math.MaxInt, math.MaxInt}
	if n < len(items) {
		last := items[n-1]
		to = itemPos{last.TurnSeq, last.Seq}
		out.Next = store.EncodeCursor(q, to)
	}
	items = items[:n]
	for k, r := range s.tools {
		p := itemPos{k.TurnSeq, k.Seq}
		if k.S == q.Session && from.less(p) && !to.less(p) && (len(q.Kinds) == 0 || slices.ContainsFunc(items, func(item model.Item) bool { return item.TurnSeq == k.TurnSeq && item.Seq == k.Seq })) {
			out.ToolCalls = append(out.ToolCalls, r.v)
		}
	}
	sort.Slice(out.ToolCalls, func(i, j int) bool {
		a, b := out.ToolCalls[i], out.ToolCalls[j]
		return lessItem(a.TurnSeq, a.ItemSeq, b.TurnSeq, b.ItemSeq)
	})
	for k, r := range s.attach {
		if k.Session == q.Session && slices.ContainsFunc(items, func(item model.Item) bool { return item.TurnSeq == k.TurnSeq && item.Seq == k.ItemSeq }) {
			out.Attachments = append(out.Attachments, store.RefOf(r.v))
		}
	}
	sort.Slice(out.Attachments, func(i, j int) bool {
		a, b := out.Attachments[i].Key, out.Attachments[j].Key
		if a.TurnSeq != b.TurnSeq || a.ItemSeq != b.ItemSeq {
			return lessItem(a.TurnSeq, a.ItemSeq, b.TurnSeq, b.ItemSeq)
		}
		return a.Index < b.Index
	})
	for i := range out.Attachments {
		out.Attachments[i].Name = cp(out.Attachments[i].Name)
	}
	c := cloneBatch(model.Batch{Items: items, ToolCalls: out.ToolCalls})
	out.Items, out.ToolCalls = c.Items, c.ToolCalls
	return out, nil
}

func (s *Store) GetAttachment(_ context.Context, key store.AttachmentKey) (model.Attachment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.attach[key]
	if !ok {
		return model.Attachment{}, fmt.Errorf("memstore: attachment %v: %w", key, store.ErrNotFound)
	}
	return cloneBatch(model.Batch{Attachments: []model.Attachment{r.v}}).Attachments[0], nil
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
		if out[i].Source.Path != out[j].Source.Path || out[i].Source.Unit != out[j].Source.Unit {
			return refLess(out[i].Source, out[j].Source)
		}
		return out[i].Key < out[j].Key
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) Search(_ context.Context, q store.SearchQuery) (store.SearchPage, error) {
	var after *hitPos
	if q.Cursor != "" {
		after = &hitPos{}
		if err := store.DecodeCursor(q, q.Cursor, after); err != nil {
			return store.SearchPage{}, err
		}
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
	var hits []hit
	for _, r := range s.sessions {
		if !s.matches(r.v, q.Filter) {
			continue
		}
		if t, ok := s.titles[r.v.Key]; ok && want[store.FieldTitle] && textindex.Match(textindex.Tokens(t.v.Title), groups) {
			hits = append(hits, hit{r.v, store.SearchHit{Session: r.v.Key, Field: store.FieldTitle, Snippet: textindex.Snippet(t.v.Title, groups, store.SnippetRunes)}})
		}
	}
	for _, r := range s.items {
		sess, ok := s.sessions[r.v.Session]
		f := store.FieldOf(r.v.Kind)
		text, searchable := store.SearchableText(r.v)
		if !ok || !searchable || !want[f] || !s.matches(sess.v, q.Filter) {
			continue
		}
		if textindex.Match(textindex.Tokens(text), groups) {
			hits = append(hits, hit{sess.v, store.SearchHit{Session: r.v.Session, Field: f, TurnSeq: cp(&r.v.TurnSeq), ItemSeq: cp(&r.v.Seq), Snippet: textindex.Snippet(*r.v.Text, groups, store.SnippetRunes)}})
		}
	}
	if after != nil {
		kept := hits[:0]
		for _, h := range hits {
			if after.hit().less(h) {
				kept = append(kept, h)
			}
		}
		hits = kept
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].less(hits[j]) })
	out := store.SearchPage{}
	if n := store.PageSize(q.Limit); len(hits) > n {
		hits = hits[:n]
		out.Next = store.EncodeCursor(q, hits[n-1].pos())
	}
	for _, h := range hits {
		out.Hits = append(out.Hits, h.h)
	}
	return out, nil
}

type hit struct {
	sess model.Session
	h    store.SearchHit
}

func (a hit) less(b hit) bool {
	if a.sess.Key != b.sess.Key {
		return newer(a.sess, b.sess)
	}
	if (a.h.TurnSeq == nil) != (b.h.TurnSeq == nil) {
		return a.h.TurnSeq == nil
	}
	if a.h.TurnSeq == nil {
		return false
	}
	return lessItem(*a.h.TurnSeq, *a.h.ItemSeq, *b.h.TurnSeq, *b.h.ItemSeq)
}

type hitPos struct {
	Session sessionPos `json:"s"`
	Item    *itemPos   `json:"i,omitempty"`
}

func (h hit) pos() hitPos {
	p := hitPos{Session: posOf(h.sess)}
	if h.h.TurnSeq != nil {
		p.Item = &itemPos{*h.h.TurnSeq, *h.h.ItemSeq}
	}
	return p
}

func (p hitPos) hit() hit {
	h := hit{sess: p.Session.session()}
	if p.Item != nil {
		h.h.TurnSeq, h.h.ItemSeq = &p.Item.Turn, &p.Item.Seq
	}
	return h
}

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
		input, output, cost := false, false, false
		for uk, u := range s.usage {
			if uk.S != k.S || u.v.TurnSeq != k.Seq {
				continue
			}
			if u.v.InputTokens != nil {
				g.row.InputTokens += *u.v.InputTokens
				input = true
			}
			if u.v.OutputTokens != nil {
				g.row.OutputTokens += *u.v.OutputTokens
				output = true
			}
			if u.v.CostUSD != nil {
				g.row.CostUSD += *u.v.CostUSD
				cost = true
			}
		}
		if !input {
			g.row.UnknownInputTokens++
		}
		if !output {
			g.row.UnknownOutputTokens++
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
	for _, v := range b.Attachments {
		v.Name = cp(v.Name)
		if v.Data != nil {
			v.Data = append([]byte{}, v.Data...)
		}
		out.Attachments = append(out.Attachments, v)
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
