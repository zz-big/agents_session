package service

import (
	"context"
	"path/filepath"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/store"
)

// Desktop is the only service the desktop WebView calls. Its request and
// response types are the wire contract: camelCase JSON, only the fields the
// frontend reads, and no internal types such as source cursors, writers or
// time.Location. The CLI keeps using Sessions and the export types.
//
// Selecting projects changes the capture scope; capture itself stays owned by
// the app process through Control.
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

// ProjectSession is a session row under a selected project; Cwd is the
// owning project directory, not necessarily the session's raw Cwd.
type ProjectSession struct {
	Session SessionKey `json:"session"`
	Title   *string    `json:"title"`
	Cwd     string     `json:"cwd"`
}

type ProjectSessionPage struct {
	Sessions []ProjectSession `json:"sessions"`
	Next     string           `json:"next"`
}

// SessionSummary is the reading header; Cwd is the session's recorded Cwd.
type SessionSummary struct {
	Session SessionKey `json:"session"`
	Title   *string    `json:"title"`
	Cwd     *string    `json:"cwd"`
}

type SearchRequest struct {
	Text   string `json:"text"`
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor"`
}

type SearchHit struct {
	Session SessionKey        `json:"session"`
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

// Projects refreshes candidates and adds recorded capture failures, so the
// picker can show why a source is missing.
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

// SelectProjects saves the scope and requests capture. Its return means the
// scope is in force, not that backfill finished.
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

// Sessions is a bounded, globally paged projection for the selected project
// catalog. It does not claim an exact-directory paging contract: a page can be
// empty while Next is set.
func (d *Desktop) Sessions(ctx context.Context, cursor string) (ProjectSessionPage, error) {
	page, err := d.r.ListSessions(ctx, store.SessionQuery{Limit: 100, Cursor: cursor})
	if err != nil {
		return ProjectSessionPage{}, err
	}
	keys := make([]model.SessionKey, 0, len(page.Sessions))
	for _, row := range page.Sessions {
		keys = append(keys, row.Session.Key)
	}
	owners := d.scope.Locate(keys)
	selected := make(map[string]bool)
	for _, path := range d.scope.Snapshot().Selected {
		selected[path] = true
	}
	out := ProjectSessionPage{Sessions: []ProjectSession{}, Next: page.Next}
	for _, row := range page.Sessions {
		cwd := owners[row.Session.Key]
		if cwd == "" && row.Session.Cwd != nil {
			candidate := filepath.Clean(*row.Session.Cwd)
			if selected[candidate] {
				cwd = candidate
			}
		}
		if cwd != "" && selected[cwd] {
			out.Sessions = append(out.Sessions, ProjectSession{Session: keyOf(row.Session.Key), Title: row.Title, Cwd: cwd})
		}
	}
	return out, nil
}

func (d *Desktop) Session(ctx context.Context, key SessionKey) (SessionSummary, error) {
	detail, err := d.r.GetSession(ctx, key.model())
	if err != nil {
		return SessionSummary{}, err
	}
	return SessionSummary{Session: keyOf(detail.Session.Key), Title: detail.Title, Cwd: detail.Session.Cwd}, nil
}

func (d *Desktop) Search(ctx context.Context, q SearchRequest) (SearchPage, error) {
	page, err := d.r.Search(ctx, store.SearchQuery{Text: q.Text, Limit: q.Limit, Cursor: q.Cursor})
	if err != nil {
		return SearchPage{}, err
	}
	out := SearchPage{Hits: make([]SearchHit, 0, len(page.Hits)), Next: page.Next}
	for _, h := range page.Hits {
		out.Hits = append(out.Hits, SearchHit{Session: keyOf(h.Session), Field: h.Field, TurnSeq: h.TurnSeq, ItemSeq: h.ItemSeq, Snippet: h.Snippet})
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
