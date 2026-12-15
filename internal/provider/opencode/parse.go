package opencode

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type builder struct {
	assemble.Recorder
}

func build(ref model.SourceRef, r record) provider.ParseResult {
	x := &builder{assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: r.session.id})}
	x.session(r.session)
	parts := map[string][]partRow{}
	for _, p := range r.parts {
		parts[p.messageID] = append(parts[p.messageID], p)
	}
	for _, m := range r.messages {
		x.message(m, parts[m.id])
	}
	res := provider.ParseResult{Batch: x.Flush()}
	for i := range res.Batch.Diagnostics {
		res.Batch.Diagnostics[i].Source = ref
	}
	return res
}

func (x *builder) session(s sessionRow) {
	x.SetVersion(s.version)
	x.SetCwd(s.directory)
	if s.parent.Valid {
		x.SetParent(s.parent.String)
	}
	x.Seen(assemble.Millis(s.created))
	x.Seen(assemble.Millis(s.active))
	if s.title.Valid && s.title.String != "" {
		x.Title(s.title.String)
	}
}

func (x *builder) message(m messageRow, parts []partRow) {
	var data messageData
	if err := json.Unmarshal([]byte(m.data), &data); err != nil {
		x.Diagnose("message:"+m.id, model.DiagnosticBadRecord, "message data is not valid JSON")
		return
	}
	x.undeclared(messageKind+m.kind, m.data)
	at := assemble.Millis(m.created)
	switch m.kind {
	case "user":
		seq := x.Next(at, m.id)
		attach := x.Attacher(seq, x.Add(seq, model.ItemUserMessage, deref(data.Text), 0, at))
		for position, f := range data.Files {
			v, err := inlineFile(f)
			attach.Add("file:"+m.id+"/"+strconv.Itoa(position), v, err)
		}
		for position, r := range data.Metadata.Attachments {
			v, err := assemble.Reference(r.Name, r.Path, r.Mime, 0)
			attach.Add("attachment:"+m.id+"/"+strconv.Itoa(position), v, err)
		}
	case "assistant":
		seq := x.Open(nil)
		if data.Model != nil {
			x.SetModel(seq, data.Model.ID)
		}
		x.usage(seq, m.id, data)
		for _, c := range data.Content {
			if c.Type == "text" {
				x.Add(seq, model.ItemAssistantMessage, c.Text, 0, at)
			}
		}
		for _, p := range parts {
			x.part(seq, p, at)
		}
		return
	case "idle":
		if x.Active() {
			end := model.TurnUnknown
			switch data.Outcome {
			case "succeeded":
				end = model.TurnCompleted
			case "failed":
				end = model.TurnError
			case "interrupted":
				end = model.TurnInterrupted
			case "":
				x.Unknown(linefile.MissingValue(messageKind+m.kind, "outcome"))
			}
			x.Finish(x.Current, end, at)
		}
	}
	for _, p := range parts {
		x.Unknown(m.kind + "_part/" + p.kind)
	}
}

func (x *builder) undeclared(kind, data string) {
	for _, unknown := range Catalog.Unknown(kind, []byte(data)) {
		x.Unknown(unknown)
	}
}

func (x *builder) usage(seq int, id string, data messageData) {
	if data.Tokens == nil {
		return
	}
	u := assemble.Tokens{Input: data.Tokens.Input, Output: data.Tokens.Output}
	if c := data.Tokens.Cache; c != nil {
		u.CacheRead, u.CacheWrite = c.Read, c.Write
	}
	x.Usage(seq, id, u)
}

func (x *builder) part(seq int, p partRow, fallback *time.Time) {
	var data partData
	key := "part:" + p.messageID + "/" + strconv.Itoa(p.ordinal)
	if err := json.Unmarshal([]byte(p.data), &data); err != nil {
		x.Diagnose(key, model.DiagnosticBadRecord, "part data is not valid JSON")
		return
	}
	x.undeclared(partKind+p.kind, p.data)
	at := fallback
	if data.Time.Created != nil {
		at = assemble.Millis(*data.Time.Created)
	}
	switch p.kind {
	case "text":
		x.Add(seq, model.ItemAssistantMessage, data.Text, 0, at)
	case "reasoning":
		x.Add(seq, model.ItemReasoning, data.Text, int64(len(data.Native.ReasoningEncryptedContent)), at)
	case "tool":
		x.tool(seq, p, data, at)
	}
}

func (x *builder) tool(seq int, p partRow, data partData, at *time.Time) {
	id := data.ID
	if p.callID.Valid && p.callID.String != "" {
		id = p.callID.String
	}
	var args string
	if data.State != nil {
		args = assemble.CompactJSON(data.State.Input)
	}
	x.ToolCall(seq, id, data.Name, args, at)
	if data.State == nil {
		return
	}
	if data.State.Status == "" {
		x.Unknown(linefile.MissingValue(partKind+p.kind, "state.status"))
	}
	if data.State.Status != "completed" && data.State.Status != "error" {
		return
	}
	var out []string
	for _, c := range data.State.Content {
		if c.Type == "text" {
			out = append(out, c.Text)
		}
	}
	x.ToolResult(seq, id, strings.Join(out, "\n"), data.State.Status == "completed", nil, at)
}

func inlineFile(f file) (model.Attachment, error) {
	if f.Source.Type != "inline" {
		return model.Attachment{}, assemble.Unsupported("unsupported file source %q", f.Source.Type)
	}
	if f.URI != "" {
		return model.Attachment{}, assemble.Unsupported("file data is stored outside the message")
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

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
