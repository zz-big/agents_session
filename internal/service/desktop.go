package service

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"asx/internal/install"
	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/store"
)

type Desktop struct {
	r          store.Reader
	scope      *projects.Manager
	control    *Control
	agentRoots func(context.Context) ([]string, error)
	agents     []Agent
	installer  *install.Installer
	remote     RemoteHost
	machines   *Machines
}

type Agent struct {
	Agent       model.Agent `json:"agent"`
	DisplayName string      `json:"displayName"`
}

func NewDesktop(r store.Reader, scope *projects.Manager, control *Control, agents []Agent, agentRoots func(context.Context) ([]string, error), installer *install.Installer, remote RemoteHost, machines *Machines) *Desktop {
	return &Desktop{r: r, scope: scope, control: control, agents: append([]Agent(nil), agents...), agentRoots: agentRoots, installer: installer, remote: remote, machines: machines}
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
	selected, err := d.selected(ctx, machine)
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
	r, err := d.reader(machine)
	if err != nil {
		return ProjectSessionPage{}, err
	}
	selected, err := d.selected(ctx, machine)
	if err != nil {
		return ProjectSessionPage{}, err
	}
	project := filepath.Clean(q.Project)
	if !slices.Contains(selected, project) {
		return ProjectSessionPage{}, fmt.Errorf("desktop: project is not selected: %s", q.Project)
	}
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
	r, err := d.reader(machine)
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
	out := SessionDetail{SessionSummary: summaryOf(detail.Session, detail.Title, len(detail.Turns), owner), AgentVersion: detail.Session.AgentVersion, Models: []string{}}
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
	r, err := d.reader(machine)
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
	r, err := d.reader(machine)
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
	r, err := d.reader(machine)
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

var ErrAttachmentNotStored = errors.New("attachment content was not captured")

func (d *Desktop) Attachment(ctx context.Context, machine string, q AttachmentKey) (AttachmentContent, error) {
	r, err := d.reader(machine)
	if err != nil {
		return AttachmentContent{}, err
	}
	v, err := r.GetAttachment(ctx, q.store())
	if err != nil {
		return AttachmentContent{}, err
	}
	if v.Data == nil {
		return AttachmentContent{}, fmt.Errorf("desktop: %w (%d bytes)", ErrAttachmentNotStored, v.Bytes)
	}
	return AttachmentContent{FileName: attachmentFileName(v), MediaType: v.MediaType, Data: v.Data}, nil
}

var ErrInsideAgentData = errors.New("refusing to write inside agent data")

var (
	ErrAttachmentWithoutPath = errors.New("attachment has no local path")
	ErrAttachmentNotOpenable = errors.New("attachment is not a document or image that opens directly")
)

var openableExtensions = map[string]bool{
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".txt": true, ".md": true, ".csv": true, ".json": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
}

func openable(path *string) bool {
	return path != nil && openableExtensions[strings.ToLower(filepath.Ext(*path))]
}

func (d *Desktop) attachmentPath(ctx context.Context, q AttachmentKey) (string, error) {
	v, err := d.r.GetAttachment(ctx, q.store())
	if err != nil {
		return "", err
	}
	if v.Path == nil || !filepath.IsAbs(*v.Path) {
		return "", fmt.Errorf("desktop: %w", ErrAttachmentWithoutPath)
	}
	if _, err := os.Lstat(*v.Path); err != nil {
		return "", fmt.Errorf("desktop: attachment file: %w", err)
	}
	return *v.Path, nil
}

func RevealAttachment(ctx context.Context, d *Desktop, q AttachmentKey, reveal func(path string) error) error {
	path, err := d.attachmentPath(ctx, q)
	if err != nil {
		return err
	}
	return reveal(path)
}

func OpenAttachment(ctx context.Context, d *Desktop, q AttachmentKey, open func(path string) error) error {
	path, err := d.attachmentPath(ctx, q)
	if err != nil {
		return err
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("desktop: attachment file: %w", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("desktop: attachment file: %w", err)
	}
	if !info.Mode().IsRegular() || !openable(&target) {
		return fmt.Errorf("desktop: %w: %s", ErrAttachmentNotOpenable, filepath.Base(path))
	}
	return open(target)
}

func SaveAttachment(ctx context.Context, d *Desktop, machine string, q AttachmentKey, choose func(fileName string) (string, error)) (bool, error) {
	content, err := d.Attachment(ctx, machine, q)
	if err != nil {
		return false, err
	}
	path, err := choose(content.FileName)
	if err != nil || path == "" {
		return false, err
	}
	if !filepath.IsAbs(path) {
		return false, fmt.Errorf("desktop: save attachment: path is not absolute: %s", path)
	}
	roots, err := d.agentRoots(ctx)
	if err != nil {
		return false, err
	}
	target := resolveExisting(path)
	for _, root := range roots {
		if within(resolveExisting(root), target) || within(filepath.Clean(root), filepath.Clean(path)) {
			return false, fmt.Errorf("desktop: save attachment: %w: %s", ErrInsideAgentData, root)
		}
	}
	if err = os.WriteFile(target, content.Data, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func resolveExisting(path string) string {
	path = filepath.Clean(path)
	var rest []string
	for dir := path; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(append([]string{resolved}, rest...)...)
		}
		if filepath.Dir(dir) == dir {
			return path
		}
		rest = append([]string{filepath.Base(dir)}, rest...)
	}
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var preferredExtensions = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp",
	"application/pdf": ".pdf", "text/plain": ".txt", "text/markdown": ".md", "application/json": ".json",
}

func attachmentFileName(v model.Attachment) string {
	if v.Name != nil {
		if base := filepath.Base(*v.Name); base != "." && base != string(filepath.Separator) && base != "" {
			return base
		}
	}
	ext := preferredExtensions[v.MediaType]
	if ext == "" {
		if all, err := mime.ExtensionsByType(v.MediaType); err == nil && len(all) > 0 {
			ext = all[0]
		}
	}
	return fmt.Sprintf("%s-%d-%d-%d%s", v.Kind, v.TurnSeq+1, v.ItemSeq, v.Index+1, ext)
}
