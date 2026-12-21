package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"asx/internal/capture"
	"asx/internal/install"
	"asx/internal/model"
	"asx/internal/pathutil"
	"asx/internal/projects"
	"asx/internal/store"
)

type Shell interface {
	ChooseFolder() (string, error)
	ChooseSaveFile(name string) (string, error)
	Reveal(path string) error
	Open(path string) error
	OpenURL(url string) error
	MoveToTrash(path string) error
	Quit()
}

var ErrNoShell = errors.New("desktop: no window to show dialogs or open files from")

type DesktopDeps struct {
	Scope      *projects.Manager
	Control    *capture.Engine
	Agents     []Agent
	AgentRoots func(context.Context) ([]string, error)
	Health     func(context.Context) (map[model.Agent]AgentHealth, error)
	Installer  *install.Installer
	Remote     RemoteHost
	Machines   *Machines
	Shell      Shell
	Command    string
	Version    string
	Repository string
	Bundle     string
	EraseData  func() error
}

type Desktop struct {
	scope      *projects.Manager
	control    *capture.Engine
	agentRoots func(context.Context) ([]string, error)
	health     func(context.Context) (map[model.Agent]AgentHealth, error)
	agents     []Agent
	installer  *install.Installer
	remote     RemoteHost
	machines   *Machines
	shell      Shell
	command    string
	version    string
	repository string
	bundle     string
	eraseData  func() error

	elsewhereMu sync.Mutex
	elsewhere   map[string][]string
}

type Agent struct {
	Agent       model.Agent `json:"agent"`
	DisplayName string      `json:"displayName"`
}

func NewDesktop(deps DesktopDeps) *Desktop {
	return &Desktop{scope: deps.Scope, control: deps.Control, agents: append([]Agent(nil), deps.Agents...), agentRoots: deps.AgentRoots, health: deps.Health,
		installer: deps.Installer, remote: deps.Remote, machines: deps.Machines, shell: deps.Shell, command: deps.Command, version: deps.Version, repository: deps.Repository, bundle: deps.Bundle, eraseData: deps.EraseData, elsewhere: map[string][]string{}}
}

func (d *Desktop) withShell() (Shell, error) {
	if d.shell == nil {
		return nil, fmt.Errorf("%w: %w", ErrNoShell, errors.ErrUnsupported)
	}
	return d.shell, nil
}

func (d *Desktop) ChooseFolder() (string, error) {
	shell, err := d.withShell()
	if err != nil {
		return "", err
	}
	return shell.ChooseFolder()
}

func (d *Desktop) Agents() []Agent { return append([]Agent(nil), d.agents...) }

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
	ReadCommand  string   `json:"readCommand"`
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
	Session    SessionKey       `json:"session"`
	FromTurn   int              `json:"fromTurn"`
	BeforeTurn *int             `json:"beforeTurn"`
	Backward   bool             `json:"backward"`
	Kinds      []model.ItemKind `json:"kinds"`
	Limit      int              `json:"limit"`
	Cursor     string           `json:"cursor"`
}

type Item struct {
	Session     SessionKey     `json:"session"`
	TurnSeq     int            `json:"turnSeq"`
	Seq         int            `json:"seq"`
	Kind        model.ItemKind `json:"kind"`
	Text        *string        `json:"text"`
	Call        *ToolCall      `json:"call"`
	Attachments []Attachment   `json:"attachments"`
}

type ToolCall struct {
	Name          string  `json:"name"`
	ArgSummary    *string `json:"argSummary"`
	ResultItemSeq *int    `json:"resultItemSeq"`
	OK            *bool   `json:"ok"`
}

type ItemPage struct {
	Items []Item `json:"items"`
	Next  string `json:"next"`
}

type AttachmentKey struct {
	Session SessionKey `json:"session"`
	TurnSeq int        `json:"turnSeq"`
	ItemSeq int        `json:"itemSeq"`
	Index   int        `json:"index"`
}

func (k AttachmentKey) store() store.AttachmentKey {
	return store.AttachmentKey{Session: k.Session.model(), TurnSeq: k.TurnSeq, ItemSeq: k.ItemSeq, Index: k.Index}
}

type Attachment struct {
	AttachmentKey
	Kind      model.AttachmentKind `json:"kind"`
	Name      *string              `json:"name"`
	MediaType string               `json:"mediaType"`
	Bytes     int64                `json:"bytes"`
	Stored    bool                 `json:"stored"`
	Path      *string              `json:"path"`
	Openable  bool                 `json:"openable"`
}

type AttachmentContent struct {
	FileName  string `json:"fileName"`
	MediaType string `json:"mediaType"`
	Data      []byte `json:"data"`
}

type ProjectSelection struct {
	Selected []string `json:"selected"`
}

func (d *Desktop) Projects(ctx context.Context, machine string) (ProjectSelection, error) {
	selected, err := d.fetchSelected(ctx, machine)
	if err != nil {
		return ProjectSelection{}, err
	}
	return ProjectSelection{Selected: selected}, nil
}

func (d *Desktop) SelectProjects(ctx context.Context, paths []string) (ProjectSelection, error) {
	snapshot, err := selectProjects(ctx, d.scope, d.control, paths)
	if err != nil {
		return ProjectSelection{}, err
	}
	return ProjectSelection{Selected: snapshot.Selected}, nil
}

func (d *Desktop) Sessions(ctx context.Context, machine string, q SessionsRequest) (ProjectSessionPage, error) {
	r, err := d.machines.Reader(machine)
	if err != nil {
		return ProjectSessionPage{}, err
	}
	selected, err := d.selected(ctx, machine)
	if err != nil {
		return ProjectSessionPage{}, err
	}
	i := slices.IndexFunc(selected, func(p string) bool { return pathutil.Same(p, q.Project) })
	if i < 0 {
		return ProjectSessionPage{}, fmt.Errorf("desktop: project is not selected: %s", q.Project)
	}
	project := selected[i]
	main := false
	page, err := r.ListSessions(ctx, store.SessionQuery{Filter: store.SessionFilter{CwdUnder: &project, Subagent: &main}, Limit: 50, Cursor: q.Cursor})
	if err != nil {
		return ProjectSessionPage{}, err
	}
	out := ProjectSessionPage{Sessions: make([]SessionSummary, 0, len(page.Sessions)), Next: page.Next}
	for _, row := range page.Sessions {
		summary := summaryOf(row.Session, row.Title, row.TurnCount, nil)
		summary.Project = project
		out.Sessions = append(out.Sessions, summary)
	}
	return out, nil
}

func summaryOf(s model.Session, title *string, turns int, owner func(string) string) SessionSummary {
	out := SessionSummary{Session: keyOf(s.Key), Title: title, Cwd: s.Cwd, Branch: s.Branch, StartedAt: s.StartedAt, LastActiveAt: s.LastActiveAt, Turns: turns}
	if s.Cwd != nil && owner != nil {
		out.Project = owner(*s.Cwd)
	}
	return out
}

func (d *Desktop) Session(ctx context.Context, machine string, key SessionKey) (SessionDetail, error) {
	r, err := d.machines.Reader(machine)
	if err != nil {
		return SessionDetail{}, err
	}
	owner, err := d.owner(ctx, machine)
	if err != nil {
		return SessionDetail{}, err
	}
	detail, err := r.GetSession(ctx, key.model())
	if err != nil {
		return SessionDetail{}, err
	}
	out := SessionDetail{SessionSummary: summaryOf(detail.Session, detail.Title, len(detail.Turns), owner), AgentVersion: detail.Session.AgentVersion, Models: []string{},
		ReadCommand: d.command + " read " + string(key.Agent) + "/" + key.NativeID}
	for _, turn := range detail.Turns {
		if turn.Model != nil {
			out.Models = append(out.Models, *turn.Model)
		}
	}
	slices.Sort(out.Models)
	out.Models = slices.Compact(out.Models)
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

func (d *Desktop) Search(ctx context.Context, machine string, q SearchRequest) (SearchPage, error) {
	r, err := d.machines.Reader(machine)
	if err != nil {
		return SearchPage{}, err
	}
	owner, err := d.owner(ctx, machine)
	if err != nil {
		return SearchPage{}, err
	}
	page, err := r.Search(ctx, store.SearchQuery{Text: q.Text, Limit: q.Limit, Cursor: q.Cursor})
	if err != nil {
		return SearchPage{}, err
	}
	out := SearchPage{Hits: make([]SearchHit, 0, len(page.Hits)), Next: page.Next}
	for _, h := range page.Hits {
		hit := SearchHit{Session: keyOf(h.Session.Key), Title: h.Title, At: h.Session.LastActiveAt, Field: h.Field, TurnSeq: h.TurnSeq, ItemSeq: h.ItemSeq, Snippet: h.Snippet}
		if h.Session.Cwd != nil {
			hit.Project = owner(*h.Session.Cwd)
		}
		out.Hits = append(out.Hits, hit)
	}
	return out, nil
}

func (d *Desktop) Items(ctx context.Context, machine string, q ItemRequest) (ItemPage, error) {
	r, err := d.machines.Reader(machine)
	if err != nil {
		return ItemPage{}, err
	}
	page, err := r.ListItems(ctx, store.ItemQuery{Session: q.Session.model(), FromTurn: q.FromTurn, BeforeTurn: q.BeforeTurn, Backward: q.Backward, Kinds: q.Kinds, Limit: q.Limit, Cursor: q.Cursor})
	if err != nil {
		return ItemPage{}, err
	}
	type position struct{ turn, item int }
	attached := make(map[position][]Attachment, len(page.Attachments))
	for _, a := range page.Attachments {
		key := AttachmentKey{Session: keyOf(a.Key.Session), TurnSeq: a.Key.TurnSeq, ItemSeq: a.Key.ItemSeq, Index: a.Key.Index}
		p := position{a.Key.TurnSeq, a.Key.ItemSeq}
		attached[p] = append(attached[p], Attachment{AttachmentKey: key, Kind: a.Kind, Name: a.Name, MediaType: a.MediaType, Bytes: a.Bytes, Stored: a.Stored, Path: a.Path, Openable: machine == "" && openable(a.Path)})
	}
	out := ItemPage{Items: make([]Item, 0, len(page.Items)), Next: page.Next}
	for _, v := range page.Items {
		item := Item{Session: keyOf(v.Session), TurnSeq: v.TurnSeq, Seq: v.Seq, Kind: v.Kind, Text: v.Text, Attachments: attached[position{v.TurnSeq, v.Seq}]}
		if item.Attachments == nil {
			item.Attachments = []Attachment{}
		}
		if c := v.Call; c != nil {
			item.Call = &ToolCall{Name: c.Name, ArgSummary: c.Args, ResultItemSeq: c.ResultSeq, OK: c.OK}
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

type OutlineTurn struct {
	TurnSeq int    `json:"turnSeq"`
	Prompt  string `json:"prompt"`
}

const OutlinePromptRunes = 80

func (d *Desktop) Outline(ctx context.Context, machine string, key SessionKey) ([]OutlineTurn, error) {
	r, err := d.machines.Reader(machine)
	if err != nil {
		return nil, err
	}
	q := store.ItemQuery{Session: key.model(), Kinds: []model.ItemKind{model.ItemUserMessage}, Limit: store.MaxPageSize}
	out := []OutlineTurn{}
	for {
		page, err := r.ListItems(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, v := range page.Items {
			if len(out) > 0 && out[len(out)-1].TurnSeq == v.TurnSeq {
				continue
			}
			prompt := ""
			if v.Text != nil {
				prompt = outlinePrompt(*v.Text)
			}
			out = append(out, OutlineTurn{TurnSeq: v.TurnSeq, Prompt: prompt})
		}
		if page.Next == "" {
			return out, nil
		}
		q.Cursor = page.Next
	}
}

func outlinePrompt(text string) string {
	var b strings.Builder
	n, space := 0, false
	for _, r := range text {
		if unicode.IsSpace(r) {
			space = n > 0
			continue
		}
		if space {
			if n == OutlinePromptRunes-1 {
				break
			}
			b.WriteByte(' ')
			n++
			space = false
		}
		b.WriteRune(r)
		if n++; n == OutlinePromptRunes {
			break
		}
	}
	return b.String()
}
