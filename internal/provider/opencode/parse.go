package opencode

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
)

type builder struct {
	ref   model.SourceRef
	key   model.SessionKey
	b     model.Batch
	turns []*assemble.Turn
	cur   *assemble.Turn
	ended bool
	known map[string]bool
}

func build(ref model.SourceRef, r record) model.Batch {
	key := model.SessionKey{Agent: Agent, NativeID: r.session.id}
	x := &builder{ref: ref, key: key, known: map[string]bool{}}
	x.session(r.session)
	parts := map[string][]partRow{}
	for _, p := range r.parts {
		parts[p.messageID] = append(parts[p.messageID], p)
	}
	for _, m := range r.messages {
		x.message(m, parts[m.id])
	}
	x.finish(model.TurnOpen)
	for _, t := range x.turns {
		x.b.Turns = append(x.b.Turns, t.Turn)
	}
	return x.b
}

func (x *builder) session(s sessionRow) {
	row := model.Session{Key: x.key, AgentVersion: nonEmpty(s.version), Cwd: nonEmpty(s.directory), StartedAt: assemble.Millis(s.created), LastActiveAt: assemble.Millis(s.updated)}
	if s.parent.Valid && s.parent.String != "" {
		row.ParentID = &s.parent.String
	}
	x.b.Sessions = append(x.b.Sessions, row)
	if s.title.Valid && s.title.String != "" {
		x.b.Titles = append(x.b.Titles, model.SessionTitle{Session: x.key, Title: s.title.String, UpdatedAt: assemble.Millis(s.updated)})
	}
}

func (x *builder) message(m messageRow, parts []partRow) {
	var data messageData
	if err := json.Unmarshal([]byte(m.data), &data); err != nil {
		x.diagnose(model.DiagnosticBadRecord, "message:"+m.id, "message data is not valid JSON")
		return
	}
	at := assemble.Millis(m.created)
	switch m.kind {
	case "user":
		x.finish(model.TurnUnknown)
		id := m.id
		t := assemble.NewTurn(model.Turn{Session: x.key, Seq: len(x.turns), NativeID: &id, StartedAt: at, End: model.TurnOpen})
		x.cur, x.ended = &t, false
		x.turns = append(x.turns, x.cur)
		seq := x.cur.Add(model.ItemUserMessage, deref(data.Text), 0, at, &x.b)
		attach := assemble.Attacher{Source: x.ref, Session: x.key, TurnSeq: x.cur.Turn.Seq, ItemSeq: seq, Batch: &x.b}
		for position, f := range data.Files {
			v, err := inlineFile(f)
			attach.Add("file:"+m.id+"/"+strconv.Itoa(position), v, err)
		}
		for position, r := range data.Metadata.Attachments {
			v, err := assemble.Reference(r.Name, r.Path, r.Mime, 0)
			attach.Add("attachment:"+m.id+"/"+strconv.Itoa(position), v, err)
		}
	case "assistant":
		t := x.open()
		if data.Model != nil && data.Model.ID != "" {
			name := data.Model.ID
			t.Turn.Model = &name
		}
		x.usage(t, m.id, data)
		for _, c := range data.Content {
			if c.Type != "text" {
				x.unknown("content/" + c.Type)
				continue
			}
			t.Add(model.ItemAssistantMessage, c.Text, 0, at, &x.b)
		}
		for _, p := range parts {
			x.part(t, p, at)
		}
		return
	case "idle":
		if x.cur != nil && !x.ended {
			x.cur.Turn.EndedAt = at
			x.ended = true
			switch data.Outcome {
			case "succeeded":
				x.cur.Turn.End = model.TurnCompleted
			case "failed":
				x.cur.Turn.End = model.TurnError
			default:
				x.cur.Turn.End = model.TurnUnknown
				x.unknown("outcome/" + data.Outcome)
			}
		}
	default:
		x.unknown("message/" + m.kind)
	}
	for _, p := range parts {
		x.unknown(m.kind + "_part/" + p.kind)
	}
}

func (x *builder) open() *assemble.Turn {
	if x.cur == nil || x.ended {
		x.finish(model.TurnUnknown)
		t := assemble.NewTurn(model.Turn{Session: x.key, Seq: len(x.turns), End: model.TurnOpen})
		x.cur, x.ended = &t, false
		x.turns = append(x.turns, x.cur)
	}
	return x.cur
}

func (x *builder) finish(end model.TurnEnd) {
	if x.cur != nil && !x.ended {
		x.cur.Turn.End = end
	}
}

func (x *builder) usage(t *assemble.Turn, id string, data messageData) {
	if data.Tokens == nil {
		return
	}
	u := model.Usage{Session: x.key, TurnSeq: t.Turn.Seq, Key: id, InputTokens: data.Tokens.Input, OutputTokens: data.Tokens.Output}
	if c := data.Tokens.Cache; c != nil {
		u.CacheRead, u.CacheWrite = c.Read, c.Write
	}
	x.b.Usage = append(x.b.Usage, u)
}

func (x *builder) part(t *assemble.Turn, p partRow, fallback *time.Time) {
	var data partData
	key := "part:" + p.messageID + "/" + strconv.Itoa(p.ordinal)
	if err := json.Unmarshal([]byte(p.data), &data); err != nil {
		x.diagnose(model.DiagnosticBadRecord, key, "part data is not valid JSON")
		return
	}
	at := fallback
	if data.Time.Created != nil {
		at = assemble.Millis(*data.Time.Created)
	}
	switch p.kind {
	case "text":
		t.Add(model.ItemAssistantMessage, data.Text, 0, at, &x.b)
	case "reasoning":
		t.Add(model.ItemReasoning, data.Text, int64(len(data.Native.ReasoningEncryptedContent)), at, &x.b)
	case "tool":
		x.tool(t, p, data, at)
	default:
		x.unknown("part/" + p.kind)
	}
}

func (x *builder) tool(t *assemble.Turn, p partRow, data partData, at *time.Time) {
	id := data.ID
	if p.callID.Valid && p.callID.String != "" {
		id = p.callID.String
	}
	var args string
	if data.State != nil && len(data.State.Input) > 0 {
		args = assemble.CompactJSON(data.State.Input)
	}
	seq := t.Add(model.ItemToolCall, assemble.CallText(data.Name, args), 0, at, &x.b)
	t.Call(id, data.Name, args, seq, &x.b)
	if data.State == nil {
		return
	}
	switch data.State.Status {
	case "completed", "error":
	case "pending", "running":
		return
	default:
		x.unknown("tool_status/" + data.State.Status)
		return
	}
	var out []string
	for _, c := range data.State.Content {
		if c.Type != "text" {
			x.unknown("tool_content/" + c.Type)
			continue
		}
		out = append(out, c.Text)
	}
	result := t.Add(model.ItemToolResult, strings.Join(out, "\n"), 0, at, &x.b)
	if id != "" {
		t.Result(id, result, data.State.Status == "completed", nil, &x.b)
	}
}

func inlineFile(f file) (model.Attachment, error) {
	if f.Source.Type != "inline" {
		return model.Attachment{}, assemble.Unsupported("unsupported file source %q", f.Source.Type)
	}
	if !strings.HasPrefix(f.Mime, "image/") {
		return model.Attachment{}, assemble.Unsupported("unverified file media type %q", f.Mime)
	}
	data, err := base64.StdEncoding.DecodeString(f.Data)
	if err != nil {
		return model.Attachment{}, errors.New("invalid base64 file data")
	}
	v := assemble.Attachment(model.AttachmentImage, f.Mime, data)
	if f.Name != "" {
		v.Name = new(f.Name)
	}
	return v, nil
}

func (x *builder) unknown(kind string) {
	key := "kind:" + kind
	if x.known[key] {
		return
	}
	x.known[key] = true
	x.diagnose(model.DiagnosticUnknownRecord, key, "unregistered OpenCode record type "+kind)
}

func (x *builder) diagnose(code model.DiagnosticCode, key, message string) {
	x.b.Diagnostics = append(x.b.Diagnostics, model.Diagnostic{Source: x.ref, Key: key, Code: code, Message: message})
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
