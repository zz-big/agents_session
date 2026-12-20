package antigravity

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

type transcripts struct {
	p       *Provider
	id, cwd string
	summary summary
}

var errRecord = errors.New("invalid Antigravity transcript record")

func (t transcripts) Start(model.SourceRef) (*checkpoint, error) {
	c := &checkpoint{Recording: linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: t.id})}}
	c.SetCwd(t.cwd)
	c.SetParent(t.summary.parent)
	if t.summary.title != "" {
		c.Title(t.summary.title)
	}
	c.Summary = t.summary.digest()
	c.Settle()
	return c, nil
}

func (t transcripts) Resume(c *checkpoint) bool { return c.Summary == t.summary.digest() }

func (t transcripts) Translate(_ linefile.Location, c *checkpoint, r record) error {
	at, step := assemble.Time(r.At), strconv.Itoa(*r.Step)
	switch r.Type {
	case userInput:
		c.Calls = nil
		seq := c.Next(at, "")
		t.media(r.Media, step, c.Attacher(seq, c.Add(seq, model.ItemUserMessage, typed(r.Content), 0, at)))
	case plannerResponse:
		c.response(r, step, at)
	case toolOutput:
		c.result(r, at)
	case compaction:
		seq := c.inTurn(at)
		c.Add(seq, model.ItemCompaction, r.Content, 0, at)
		c.tokens(seq, r, step)
	}
	return nil
}

func (c *checkpoint) inTurn(at *time.Time) int {
	if c.Has(c.Current) {
		return c.Current
	}
	return c.Open(at)
}

func (c *checkpoint) response(r record, step string, at *time.Time) {
	seq := c.Open(at)
	c.SetModel(seq, r.Model)
	c.tokens(seq, r, step)
	if r.Thinking != "" {
		c.Add(seq, model.ItemReasoning, r.Thinking, 0, at)
	}
	if r.Content != "" {
		c.Add(seq, model.ItemAssistantMessage, r.Content, 0, at)
	}
	c.Calls = nil
	for i, call := range r.Calls {
		id := step + "/" + strconv.Itoa(i)
		c.ToolCall(seq, id, call.Name, assemble.CompactJSON(call.Args), at)
		c.Calls = append(c.Calls, id)
	}
	if len(r.Calls) == 0 {
		c.Finish(seq, model.TurnCompleted, at)
	}
}

func (c *checkpoint) result(r record, at *time.Time) {
	id := ""
	if len(c.Calls) > 0 {
		id, c.Calls = c.Calls[0], c.Calls[1:]
	}
	c.ToolResult(c.inTurn(at), id, output(r.Content), r.Status != statusError, nil, at)
}

func (c *checkpoint) tokens(seq int, r record, step string) {
	if r.Input != nil || r.Output != nil || r.CacheRead != nil {
		c.Usage(seq, step, assemble.Tokens{Input: r.Input, Output: r.Output, CacheRead: r.CacheRead})
	}
}

func (t transcripts) media(files []media, step string, attach *assemble.Attacher) {
	for i, f := range files {
		v, err := t.uploaded(f)
		attach.Add("media:"+step+"/"+strconv.Itoa(i), v, err)
	}
}

func (t transcripts) uploaded(f media) (model.Attachment, error) {
	name := filepath.Base(f.URI)
	for _, root := range t.p.Roots {
		marker := "/" + filepath.ToSlash(filepath.Join(".gemini", filepath.Base(root), "brain", t.id, ".user_uploaded")) + "/"
		if _, rel, ok := strings.Cut(filepath.ToSlash(f.URI), marker); !ok || rel != name || !strings.HasPrefix(f.Mime, "image/") {
			continue
		}
		a, err := filesource.ReadAttachment(filepath.Join(root, "brain", t.id, ".user_uploaded", name), name, model.AttachmentImage, f.Mime)
		if errors.Is(err, fs.ErrNotExist) {
			return model.Attachment{}, fmt.Errorf("uploaded image %s is missing", name)
		}
		return a, err
	}
	return assemble.Reference(name, f.URI, f.Mime, 0)
}
