package readview

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"asx/internal/model"
	"asx/internal/readmodel"
	"asx/internal/redact"
	"asx/internal/store"
)

func merge(dst, src map[string]int) {
	for kind, n := range src {
		dst[kind] += n
	}
}
func Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'" }

func clean(s string, limit int, raw bool) (string, int, map[string]int) {
	counts := map[string]int{}
	if raw {
		value := cut(s, limit)
		if len(value) < len(s) {
			value = strings.Clone(value)
		}
		return value, len(s), counts
	}
	value, matches := redact.Apply(s)
	n := len(cut(value, limit))
	delta := 0
	for _, m := range matches {
		start := m.Start + delta
		end := start + len("[redacted:"+m.Type+"]")
		if start < n && end > n {
			n = start
		}
		if end <= n {
			counts[m.Type]++
		}
		delta += end - start - (m.End - m.Start)
	}
	result := value[:n]
	if n < len(value) {
		result = strings.Clone(result)
	}
	return result, len(value), counts
}
func cut(s string, limit int) string {
	if limit <= 0 || len(s) <= limit {
		return s
	}
	n := limit
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
func safeCommand(args []string, raw bool) *string {
	if !raw {
		for _, a := range args {
			if _, m := redact.Apply(a); len(m) > 0 {
				return nil
			}
		}
	}
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = Quote(a)
	}
	s := strings.Join(parts, " ")
	return &s
}
func readCommand(key model.SessionKey, turn int, o Options) *string {
	args := []string{o.Command, "read", string(key.Agent) + "/" + key.NativeID, "--turn", fmt.Sprint(turn), "--full"}
	if o.Raw {
		args = append(args, "--raw")
	}
	return safeCommand(args, o.Raw)
}

func olderCommand(key model.SessionKey, before int, o Options) *string {
	args := []string{o.Command, "read", string(key.Agent) + "/" + key.NativeID, "--before", fmt.Sprint(before), "--session-bytes", fmt.Sprint(o.SessionBytes), "--item-bytes", fmt.Sprint(o.ItemBytes)}
	if o.Raw {
		args = append(args, "--raw")
	}
	if o.Tools {
		args = append(args, "--tools")
	}
	if o.AllReplies {
		args = append(args, "--replies", "all")
	}
	return safeCommand(args, o.Raw)
}

func prepareItem(e readmodel.Entry, key model.SessionKey, o Options) (Item, map[string]int) {
	text := e.Text
	if !o.Full && e.ToolCall != nil {
		c := e.ToolCall
		s := c.Name
		if c.ArgSummary != nil {
			s += " " + *c.ArgSummary
		}
		s += " [" + readmodel.ToolState(c.OK) + "]"
		text = &s
	}
	out := Item{Seq: e.Seq, Kind: e.Kind, Bytes: e.Bytes}
	counts := map[string]int{}
	if text != nil {
		limit := o.ItemBytes
		if o.Full {
			limit = 0
		}
		value, original, c := clean(*text, limit, o.Raw)
		out.Text = &value
		out.OriginalBytes = original
		out.Truncated = len(value) < original
		counts = c
		if out.Truncated {
			out.ReadCommand = readCommand(key, e.TurnSeq, o)
		}
	}
	for _, a := range e.Attachments {
		if a.Name != nil {
			name, _, c := clean(*a.Name, 0, o.Raw)
			a.Name = &name
			merge(counts, c)
		}
		out.Attachments = append(out.Attachments, a.Label())
	}
	return out, counts
}
func prepareHeader(d store.SessionDetail, o Options) (Header, map[string]int) {
	counts := map[string]int{}
	field := func(s *string) *string {
		if s == nil {
			return nil
		}
		v, _, c := clean(*s, 0, o.Raw)
		merge(counts, c)
		return &v
	}
	s := d.Session
	agent, id := string(s.Key.Agent), s.Key.NativeID
	h := Header{Agent: *field(&agent), SessionID: *field(&id), Title: field(d.Title), RepoID: field(s.RepoID), Branch: field(s.Branch), Cwd: field(s.Cwd), TurnCount: len(d.Turns)}
	if s.LastActiveAt != nil {
		v := s.LastActiveAt.UTC().Format(time.RFC3339Nano)
		h.LastActiveAt = &v
	}
	return h, counts
}
func prepareTurn(t model.Turn, o Options) turnView {
	out := turnView{Turn: Turn{Seq: t.Seq, NoReply: true, Items: []Item{}}, cost: TurnCost, counts: map[string]int{}}
	if t.End != "" && t.End != model.TurnUnknown {
		v, _, c := clean(string(t.End), 0, o.Raw)
		out.End = &v
		merge(out.counts, c)
	}
	if t.Model != nil {
		v, _, c := clean(*t.Model, 0, o.Raw)
		out.Model = &v
		merge(out.counts, c)
	}
	return out
}

func (item Item) cost() int {
	n := 0
	if item.Text != nil {
		n = len(*item.Text)
	}
	for _, label := range item.Attachments {
		n += len(label)
	}
	return n
}
