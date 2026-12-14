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
	return &checkpoint{Recording: linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: id})}, Durations: map[string]int64{}}, nil
}

func (transcripts) Resume(c *checkpoint) bool { return c.Durations != nil }

var errRecord = errors.New("invalid DeepSeek Harness session record")

func (transcripts) Decode(line []byte) (record, string, error) {
	r, ok := decodeRecord(line)
	if !ok {
		return record{}, "", errRecord
	}
	return r, r.Type, nil
}

func (t transcripts) Translate(_ linefile.Location, c *checkpoint, r record) error {
	return c.consume(t.p, r, assemble.Millis(r.Time))
}

func (c *checkpoint) end(end model.TurnEnd, at *time.Time) {
	if c.Active() {
		c.Finish(c.Current, end, at)
	}
}

func with[T any](r record, use func(T)) error {
	var v T
	if err := json.Unmarshal(r.Data, &v); err != nil {
		return fmt.Errorf("%w: %s data: %v", errRecord, r.Type, err)
	}
	use(v)
	return nil
}

func (c *checkpoint) consume(p *Provider, r record, at *time.Time) error {
	switch r.Type {
	case "session":
		c.header(r)
	case "turn/start":
		return with(r, func(d turnData) {
			clear(c.Durations)
			c.Next(at, strconv.Itoa(d.Turn))
		})
	case "turn/end":
		return with(r, func(d turnData) { c.turnEnd(d, at) })
	case "user/message":
		return with(r, func(m message) { c.user(p, m, at) })
	case "assistant/message":
		return with(r, func(d assistantData) { c.assistant(d, at) })
	case "tool/call":
		return with(r, func(d toolCallData) { c.ToolCall(c.Open(at), d.CallID, d.Name, d.Arguments, at) })
	case "job/settled":
		return with(r, c.settled)
	case "tool/result":
		return with(r, func(d toolResultData) { c.result(d.Message, at) })
	case "session/title":
		return with(r, func(d titleData) { c.title(d) })
	case "request/header":
		return with(r, func(d headerData) { c.model(d.Header.Config.Model) })
	}
	return nil
}

func (c *checkpoint) turnEnd(d turnData, at *time.Time) {
	kind := ""
	if d.Reason != nil {
		kind = d.Reason.Kind
	}
	switch kind {
	case "completed":
		c.end(model.TurnCompleted, at)
	case "error":
		c.end(model.TurnError, at)
	default:
		c.Unknown("turn_end/" + kind)
		c.end(model.TurnUnknown, at)
	}
}

func (c *checkpoint) settled(d jobData) {
	if c.Current >= 0 && c.Awaits(c.Current, d.ToolCall.CallID) && d.StartedAt > 0 && d.FinishedAt >= d.StartedAt {
		c.Durations[d.ToolCall.CallID] = d.FinishedAt - d.StartedAt
	}
}

func (c *checkpoint) title(d titleData) {
	if title := strings.TrimSpace(d.Title); title != "" {
		c.Title(title)
	}
}

func (c *checkpoint) header(r record) {
	if c.Settled {
		return
	}
	c.Settle()
	if r.ID != c.Session.Key.NativeID {
		c.Diagnose("session_id", model.DiagnosticIdentityConflict, fmt.Sprintf("session header names %q, directory names %q", r.ID, c.Session.Key.NativeID))
	}
	c.SetCwd(r.Cwd)
	c.Seen(assemble.Millis(r.CreatedAt))
}

func (c *checkpoint) user(p *Provider, m message, at *time.Time) {
	if contextSources[m.Source.Kind] {
		return
	}
	if m.Source.Kind != "user" {
		c.Unknown("user_source/" + m.Source.Kind)
		return
	}
	for _, part := range m.Content {
		if part.Type != "text" && part.Type != "image" {
			c.Unknown("input/" + part.Type)
		}
	}
	seq := c.Open(at)
	attach := c.Attacher(seq, c.Add(seq, model.ItemUserMessage, texts(m.Content), 0, at))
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

func (c *checkpoint) assistant(d assistantData, at *time.Time) {
	seq := c.Open(at)
	c.model(d.Message.Source.Model)
	for _, p := range d.Message.Content {
		switch p.Type {
		case "text":
			c.Add(seq, model.ItemAssistantMessage, p.Text, 0, at)
		case "reasoning":
			c.Add(seq, model.ItemReasoning, p.Text, 0, at)
		case "tool-call":
		default:
			c.Unknown("part/" + p.Type)
		}
	}
	if u := d.Usage; u != nil {
		c.Usage(seq, d.Message.ID, assemble.Tokens{Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CacheReadTokens, CacheWrite: u.CacheWriteTokens})
	}
}

func (c *checkpoint) result(m message, at *time.Time) {
	if c.Current < 0 || !c.Awaits(c.Current, m.ToolCallID) {
		return
	}
	var dur *time.Duration
	if ms, ok := c.Durations[m.ToolCallID]; ok {
		dur = new(time.Duration(ms) * time.Millisecond)
		delete(c.Durations, m.ToolCallID)
	}
	c.ToolResult(c.Current, m.ToolCallID, texts(m.Content), !m.IsError, dur, at)
}

func (c *checkpoint) model(name string) {
	if c.Active() {
		c.SetModel(c.Current, name)
	}
}
