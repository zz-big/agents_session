package service

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/store"
)

type Desktop struct {
	r       store.Reader
	scope   *projects.Manager
	control *Control
}

func NewDesktop(r store.Reader, scope *projects.Manager, control *Control) *Desktop {
	return &Desktop{r: r, scope: scope, control: control}
}

type SessionKey struct {
	Agent    model.Agent `json:"agent"`
	NativeID string      `json:"nativeId"`
}

func (k SessionKey) model() model.SessionKey {
	return model.SessionKey{Agent: k.Agent, NativeID: k.NativeID}
}

func keyOf(k model.SessionKey) SessionKey { return SessionKey{Agent: k.Agent, NativeID: k.NativeID} }

type SessionsRequest struct {
	Project string `json:"project"`
	Cursor  string `json:"cursor"`
}

type SessionSummary struct {
	Session      SessionKey `json:"session"`
	Title        *string    `json:"title"`
	Cwd          *string    `json:"cwd"`
	Project      string     `json:"project"`
	Branch       *string    `json:"branch"`
	StartedAt    *time.Time `json:"startedAt"`
	LastActiveAt *time.Time `json:"lastActiveAt"`
	Turns        int        `json:"turns"`
}

type ProjectSessionPage struct {
	Sessions []SessionSummary `json:"sessions"`
	Next     string           `json:"next"`
}

type SessionDetail struct {
	SessionSummary
	AgentVersion *string  `json:"agentVersion"`
	Models       []string `json:"models"`
	InputTokens  int64    `json:"inputTokens"`
	OutputTokens int64    `json:"outputTokens"`
	CacheRead    int64    `json:"cacheRead"`
}

type SearchRequest struct {
	Text   string `json:"text"`
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor"`
}

type SearchHit struct {
	Session SessionKey        `json:"session"`
	Title   *string           `json:"title"`
	Project string            `json:"project"`
	At      *time.Time        `json:"at"`
	Field   store.SearchField `json:"field"`
	TurnSeq *int              `json:"turnSeq"`
	ItemSeq *int              `json:"itemSeq"`
	Snippet string            `json:"snippet"`
}

type SearchPage struct {
	Hits []SearchHit `json:"hits"`
	Next string      `json:"next"`
}

type ItemRequest struct {
	Session  SessionKey       `json:"session"`
	FromTurn int              `json:"fromTurn"`
	Kinds    []model.ItemKind `json:"kinds"`
	Limit    int              `json:"limit"`
	Cursor   string           `json:"cursor"`
}

type Item struct {
	Session SessionKey     `json:"session"`
	TurnSeq int            `json:"turnSeq"`
	Seq     int            `json:"seq"`
	Kind    model.ItemKind `json:"kind"`
	Text    *string        `json:"text"`
}

type ToolCall struct {
	Session       SessionKey `json:"session"`
	TurnSeq       int        `json:"turnSeq"`
	ItemSeq       int        `json:"itemSeq"`
	Name          string     `json:"name"`
	ArgSummary    *string    `json:"argSummary"`
	ResultItemSeq *int       `json:"resultItemSeq"`
	OK            *bool      `json:"ok"`
}

type ItemPage struct {
	Items     []Item     `json:"items"`
	ToolCalls []ToolCall `json:"toolCalls"`
	Next      string     `json:"next"`
}

func (d *Desktop) Projects(ctx context.Context) (projects.Snapshot, error) {
	snapshot, err := d.scope.Refresh(ctx)
	if err != nil {
		return projects.Snapshot{}, err
	}
	failures, err := d.r.SourceErrors(ctx, 100)
	if err != nil {
		if ctx.Err() != nil {
			return projects.Snapshot{}, ctx.Err()
		}
		snapshot.Issues = append(snapshot.Issues, projects.Issue{Message: "projects: read capture errors: " + err.Error()})
	} else {
		for _, failure := range failures {
			snapshot.Issues = append(snapshot.Issues, projects.Issue{Agent: failure.Ref.Agent, Path: failure.Ref.Path, Message: failure.Error})
		}
	}
	return snapshot, nil
}

func (d *Desktop) SelectProjects(ctx context.Context, paths []string) (projects.Snapshot, error) {
	snapshot, err := d.scope.Select(ctx, paths)
	if err != nil {
		return projects.Snapshot{}, err
	}
	if len(snapshot.Selected) > 0 {
		d.control.Resume()
	} else {
		d.control.ReconcileNow()
	}
	return snapshot, nil
}

func (d *Desktop) Sessions(ctx context.Context, q SessionsRequest) (ProjectSessionPage, error) {
	project := filepath.Clean(q.Project)
	if !d.selected(project) {
		return ProjectSessionPage{}, fmt.Errorf("desktop: project is not selected: %s", q.Project)
	}
	main := false
	page, err := d.r.ListSessions(ctx, store.SessionQuery{Filter: store.SessionFilter{CwdUnder: &project, Subagent: &main}, Limit: 50, Cursor: q.Cursor})
	if err != nil {
		return ProjectSessionPage{}, err
	}
	out := ProjectSessionPage{Sessions: make([]SessionSummary, 0, len(page.Sessions)), Next: page.Next}
	for _, row := range page.Sessions {
		summary := d.summary(row.Session, row.Title, row.TurnCount)
		summary.Project = project
		out.Sessions = append(out.Sessions, summary)
	}
	return out, nil
}

func (d *Desktop) selected(project string) bool {
	for _, path := range d.scope.Snapshot().Selected {
		if path == project {
			return true
		}
	}
	return false
}

func (d *Desktop) summary(s model.Session, title *string, turns int) SessionSummary {
	out := SessionSummary{Session: keyOf(s.Key), Title: title, Cwd: s.Cwd, Branch: s.Branch, StartedAt: s.StartedAt, LastActiveAt: s.LastActiveAt, Turns: turns}
	if s.Cwd != nil {
		out.Project = d.scope.Owner(*s.Cwd)
	}
	return out
}

func (d *Desktop) Session(ctx context.Context, key SessionKey) (SessionDetail, error) {
	detail, err := d.r.GetSession(ctx, key.model())
	if err != nil {
		return SessionDetail{}, err
	}
	out := SessionDetail{SessionSummary: d.summary(detail.Session, detail.Title, len(detail.Turns)), AgentVersion: detail.Session.AgentVersion, Models: []string{}}
	models := make(map[string]bool)
	for _, turn := range detail.Turns {
		if turn.Model != nil && !models[*turn.Model] {
			models[*turn.Model] = true
			out.Models = append(out.Models, *turn.Model)
		}
	}
	sort.Strings(out.Models)
	for _, u := range detail.Usage {
		out.InputTokens += value(u.InputTokens)
		out.OutputTokens += value(u.OutputTokens)
		out.CacheRead += value(u.CacheRead)
	}
	return out, nil
}

func value(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func (d *Desktop) Search(ctx context.Context, q SearchRequest) (SearchPage, error) {
	page, err := d.r.Search(ctx, store.SearchQuery{Text: q.Text, Limit: q.Limit, Cursor: q.Cursor})
	if err != nil {
		return SearchPage{}, err
	}
	out := SearchPage{Hits: make([]SearchHit, 0, len(page.Hits)), Next: page.Next}
	sessions := make(map[model.SessionKey]store.SessionDetail)
	for _, h := range page.Hits {
		detail, ok := sessions[h.Session]
		if !ok {
			if detail, err = d.r.GetSession(ctx, h.Session); err != nil {
				return SearchPage{}, err
			}
			sessions[h.Session] = detail
		}
		summary := d.summary(detail.Session, detail.Title, len(detail.Turns))
		out.Hits = append(out.Hits, SearchHit{Session: keyOf(h.Session), Title: summary.Title, Project: summary.Project, At: summary.LastActiveAt, Field: h.Field, TurnSeq: h.TurnSeq, ItemSeq: h.ItemSeq, Snippet: h.Snippet})
	}
	return out, nil
}

func (d *Desktop) Items(ctx context.Context, q ItemRequest) (ItemPage, error) {
	page, err := d.r.ListItems(ctx, store.ItemQuery{Session: q.Session.model(), FromTurn: q.FromTurn, Kinds: q.Kinds, Limit: q.Limit, Cursor: q.Cursor})
	if err != nil {
		return ItemPage{}, err
	}
	out := ItemPage{Items: make([]Item, 0, len(page.Items)), ToolCalls: make([]ToolCall, 0, len(page.ToolCalls)), Next: page.Next}
	for _, v := range page.Items {
		out.Items = append(out.Items, Item{Session: keyOf(v.Session), TurnSeq: v.TurnSeq, Seq: v.Seq, Kind: v.Kind, Text: v.Text})
	}
	for _, c := range page.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, ToolCall{Session: keyOf(c.Session), TurnSeq: c.TurnSeq, ItemSeq: c.ItemSeq, Name: c.Name, ArgSummary: c.ArgSummary, ResultItemSeq: c.ResultItemSeq, OK: c.OK})
	}
	return out, nil
}
