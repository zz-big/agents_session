package deepseek

import (
	"crypto/sha256"
	"encoding/hex"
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

func (transcripts) Resume(c *checkpoint) bool { return c.consistent() }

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

func with[T any](r record, use func(T)) error {
	var v T
	if err := json.Unmarshal(r.Data, &v); err != nil {
		return fmt.Errorf("%w: %s data: %v", errRecord, r.Type, err)
	}
	use(v)
	return nil
}

func (c *checkpoint) consume(p *Provider, r record, at *time.Time, b *model.Batch) error {
	switch r.Type {
	case "session":
		c.header(r, b)
	case "turn/start":
		return with(r, func(d turnData) {
			clear(c.Durations)
			c.Next(at, new(strconv.Itoa(d.Turn)), b)
		})
	case "turn/end":
		return with(r, func(d turnData) { c.turnEnd(d, at, b) })
	case "user/message":
		return with(r, func(m message) { c.user(p, m, at, b) })
	case "assistant/message":
		return with(r, func(d assistantData) { c.assistant(d, at, b) })
	case "tool/call":
		return with(r, func(d toolCallData) { c.Open(at, b).ToolCall(d.CallID, d.Name, d.Arguments, at, b) })
	case "job/settled":
		return with(r, c.settled)
	case "tool/result":
		return with(r, func(d toolResultData) { c.result(d.Message, at, b) })
	case "session/title":
		return with(r, func(d titleData) { c.title(d, at, b) })
	case "request/header":
		return with(r, func(d headerData) { c.model(d.Header.Config.Model, b) })
	}
	return nil
}

func (c *checkpoint) turnEnd(d turnData, at *time.Time, b *model.Batch) {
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
}

func (c *checkpoint) settled(d jobData) {
	if c.Current != nil && c.Current.Awaits(d.ToolCall.CallID) && d.StartedAt > 0 && d.FinishedAt >= d.StartedAt {
		c.Durations[d.ToolCall.CallID] = d.FinishedAt - d.StartedAt
	}
}

func (c *checkpoint) title(d titleData, at *time.Time, b *model.Batch) {
	if title := strings.TrimSpace(d.Title); title != "" {
		b.Titles = append(b.Titles, model.SessionTitle{Session: c.Session.Key, Title: title})
	}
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
	attach := t.Attacher(item, b)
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
	if !ok || !isSHA256(digest) {
		return model.Attachment{}, assemble.Unsupported("attachment id %q is not a sha256 object", ref.ID)
	}
	a, err := filesource.ReadAttachment(filepath.Join(p.objects, digest[:2], digest), ref.Name, model.AttachmentImage, ref.MediaType)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return model.Attachment{}, fmt.Errorf("attachment object %s is missing", ref.ID)
	case err != nil:
		return model.Attachment{}, fmt.Errorf("attachment object %s: %w", ref.ID, err)
	}
	if sum := sha256.Sum256(a.Data); a.Data != nil && hex.EncodeToString(sum[:]) != digest {
		return model.Attachment{}, fmt.Errorf("attachment object %s: %w", ref.ID, errDigestMismatch)
	}
	return a, nil
}

var errDigestMismatch = errors.New("attachment content does not match its digest")

func isSHA256(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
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
