package deepseek

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

type transcripts struct{ p *Provider }

func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {
	id, ok := t.p.sessionID(ref)
	if !ok {
		return nil, fmt.Errorf("deepseek: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	return &checkpoint{Timeline: assemble.NewTimeline(model.Session{Key: model.SessionKey{Agent: Agent, NativeID: id}}), Durations: map[string]int64{}}, nil
}

func (transcripts) Resume(_ model.SourceRef, c *checkpoint) bool { return c.consistent() }

func (transcripts) Identity(c *checkpoint) (model.Session, bool) { return c.Session, c.Header }

var errRecord = errors.New("invalid DeepSeek Harness session record")

func (t transcripts) Line(_ linefile.Location, c *checkpoint, line []byte, b *model.Batch) error {
	r, ok := decodeRecord(line)
	if !ok {
		return errRecord
	}
	Catalog.Check(r.Type, b)
	return c.consume(t.p, r, assemble.Millis(r.Time), b)
}

func data[T any](r record) (T, error) {
	var v T
	if err := json.Unmarshal(r.Data, &v); err != nil {
		return v, fmt.Errorf("%w: %s data: %v", errRecord, r.Type, err)
	}
	return v, nil
}

func (c *checkpoint) consume(p *Provider, r record, at *time.Time, b *model.Batch) error {
	switch r.Type {
	case "session":
		c.header(r, b)
	case "turn/start":
		d, err := data[turnData](r)
		if err != nil {
			return err
		}
		c.Close(model.TurnUnknown, b)
		t := c.Begin(at, b)
		t.Turn.NativeID = new(strconv.Itoa(d.Turn))
		b.Turns = append(b.Turns, t.Turn)
	case "turn/end":
		d, err := data[turnData](r)
		if err != nil {
			return err
		}
		kind := ""
		if d.Reason != nil {
			kind = d.Reason.Kind
		}
		switch kind {
		case "completed":
			c.End(model.TurnCompleted, at, b)
		case "error":
			c.End(model.TurnError, at, b)
		default:
			linefile.Unknown(b, "turn_end/"+kind)
			c.End(model.TurnUnknown, at, b)
		}
	case "user/message":
		m, err := data[message](r)
		if err != nil {
			return err
		}
		c.user(p, m, at, b)
	case "assistant/message":
		d, err := data[assistantData](r)
		if err != nil {
			return err
		}
		c.assistant(d, at, b)
	case "tool/call":
		d, err := data[toolCallData](r)
		if err != nil {
			return err
		}
		t := c.Open(at, b)
		seq := t.Add(model.ItemToolCall, assemble.CallText(d.Name, d.Arguments), 0, at, b)
		t.Call(d.CallID, d.Name, d.Arguments, seq, b)
	case "job/settled":
		d, err := data[jobData](r)
		if err != nil {
			return err
		}
		if d.ToolCall.CallID != "" && d.StartedAt > 0 && d.FinishedAt >= d.StartedAt {
			c.Durations[d.ToolCall.CallID] = d.FinishedAt - d.StartedAt
		}
	case "tool/result":
		d, err := data[toolResultData](r)
		if err != nil {
			return err
		}
		c.result(d.Message, at, b)
	case "session/title":
		d, err := data[titleData](r)
		if err != nil {
			return err
		}
		if title := strings.TrimSpace(d.Title); title != "" {
			b.Titles = append(b.Titles, model.SessionTitle{Session: c.Session.Key, Title: title, UpdatedAt: at})
		}
	case "request/header":
		d, err := data[headerData](r)
		if err != nil {
			return err
		}
		c.model(d.Header.Config.Model, b)
	}
	return nil
}

func (c *checkpoint) header(r record, b *model.Batch) {
	if c.Header {
		return
	}
	c.Header = true
	if r.ID != c.Session.Key.NativeID {
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: "session_id", Code: model.DiagnosticIdentityConflict, Message: fmt.Sprintf("session header names %q, directory names %q", r.ID, c.Session.Key.NativeID)})
	}
	if r.Cwd != "" {
		c.Session.Cwd = new(r.Cwd)
	}
	if at := assemble.Millis(r.CreatedAt); at != nil {
		c.Session.StartedAt = at
	}
	c.Touch(assemble.Millis(r.CreatedAt), b)
}

func (c *checkpoint) user(p *Provider, m message, at *time.Time, b *model.Batch) {
	if contextSources[m.Source.Kind] {
		return
	}
	if m.Source.Kind != "user" {
		linefile.Unknown(b, "user_source/"+m.Source.Kind)
		return
	}
	for _, part := range m.Content {
		if part.Type != "text" && part.Type != "image" {
			linefile.Unknown(b, "input/"+part.Type)
		}
	}
	t := c.Open(at, b)
	item := t.Add(model.ItemUserMessage, texts(m.Content), 0, at, b)
	attach := assemble.Attacher{Session: c.Session.Key, TurnSeq: t.Turn.Seq, ItemSeq: item, Batch: b}
	for position, part := range m.Content {
		if part.Type == "image" {
			v, err := p.image(part)
			attach.Add(fmt.Sprintf("attachment:%s:%d", m.ID, position), v, err)
		}
	}
}

func (p *Provider) image(part part) (model.Attachment, error) {
	ref := part.Attachment
	if ref == nil {
		return model.Attachment{}, errors.New("image without an attachment")
	}
	digest, ok := strings.CutPrefix(ref.ID, "sha256:")
	if !ok || !filesource.IsSHA256(digest) {
		return model.Attachment{}, assemble.Unsupported("attachment id %q is not a sha256 object", ref.ID)
	}
	a, err := filesource.ReadAttachment(filepath.Join(p.objects, digest[:2], digest), model.AttachmentImage, ref.MediaType, digest)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return model.Attachment{}, fmt.Errorf("attachment object %s is missing", ref.ID)
	case err != nil:
		return model.Attachment{}, fmt.Errorf("attachment object %s: %w", ref.ID, err)
	}
	if ref.Name != "" {
		a.Name = new(ref.Name)
	}
	return a, nil
}

func (c *checkpoint) assistant(d assistantData, at *time.Time, b *model.Batch) {
	t := c.Open(at, b)
	c.model(d.Message.Source.Model, b)
	for _, p := range d.Message.Content {
		switch p.Type {
		case "text":
			t.Add(model.ItemAssistantMessage, p.Text, 0, at, b)
		case "reasoning":
			t.Add(model.ItemReasoning, p.Text, 0, at, b)
		case "tool-call":
		default:
			linefile.Unknown(b, "part/"+p.Type)
		}
	}
	if u := d.Usage; u != nil {
		b.Usage = append(b.Usage, model.Usage{Session: c.Session.Key, TurnSeq: t.Turn.Seq, Key: d.Message.ID, InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CacheRead: u.CacheReadTokens, CacheWrite: u.CacheWriteTokens})
	}
}

func (c *checkpoint) result(m message, at *time.Time, b *model.Batch) {
	if c.Current == nil || !c.Current.Awaits(m.ToolCallID) {
		return
	}
	c.Touch(at, b)
	var dur *time.Duration
	if ms, ok := c.Durations[m.ToolCallID]; ok {
		dur = new(time.Duration(ms) * time.Millisecond)
		delete(c.Durations, m.ToolCallID)
	}
	seq := c.Current.Add(model.ItemToolResult, texts(m.Content), 0, at, b)
	c.Current.Result(m.ToolCallID, seq, !m.IsError, dur, b)
}

func (c *checkpoint) model(name string, b *model.Batch) {
	if name == "" || c.Current == nil || c.Ended || (c.Current.Turn.Model != nil && *c.Current.Turn.Model == name) {
		return
	}
	c.Current.Turn.Model = new(name)
	b.Turns = append(b.Turns, c.Current.Turn)
}
