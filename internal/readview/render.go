package readview

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
)

type renderer struct {
	w                    io.Writer
	json                 bool
	firstTurn, firstItem bool
}

func (v *renderer) begin(h Header, omitted *Omission) error {
	if v.json {
		b, err := json.Marshal(h)
		if err != nil {
			return err
		}
		if _, err = v.w.Write(b[:len(b)-1]); err != nil {
			return err
		}
		if _, err = io.WriteString(v.w, `,"omitted":`); err != nil {
			return err
		}
		if err = json.NewEncoder(v.w).Encode(omitted); err != nil {
			return err
		}
		_, err = io.WriteString(v.w, `,"turns":[`)
		v.firstTurn = true
		return err
	}
	if _, err := fmt.Fprintf(v.w, "%s/%s  %s\nrepo=%s branch=%s cwd=%s last_active=%s turns=%d\n", h.Agent, h.SessionID, value(h.Title), value(h.RepoID), value(h.Branch), value(h.Cwd), value(h.LastActiveAt), h.TurnCount); err != nil {
		return err
	}
	if omitted != nil {
		_, err := fmt.Fprintf(v.w, "omitted turns %d..%d (%d); read: %s\n", omitted.First, omitted.Last, omitted.Count, commandValue(omitted.ReadCommand))
		return err
	}
	return nil
}
func (v *renderer) beginTurn(t Turn) error {
	if v.json {
		if !v.firstTurn {
			if _, err := io.WriteString(v.w, ","); err != nil {
				return err
			}
		}
		v.firstTurn = false
		v.firstItem = true
		b, err := json.Marshal(struct {
			Seq   int     `json:"seq"`
			End   *string `json:"end"`
			Model *string `json:"model"`
		}{t.Seq, t.End, t.Model})
		if err != nil {
			return err
		}
		if _, err = v.w.Write(b[:len(b)-1]); err != nil {
			return err
		}
		_, err = io.WriteString(v.w, `,"items":[`)
		return err
	}
	_, err := fmt.Fprintf(v.w, "Turn %d end=%s model=%s\n", t.Seq, value(t.End), value(t.Model))
	return err
}
func (v *renderer) item(item Item) error {
	if v.json {
		if !v.firstItem {
			if _, err := io.WriteString(v.w, ","); err != nil {
				return err
			}
		}
		v.firstItem = false
		return json.NewEncoder(v.w).Encode(item)
	}
	if _, err := fmt.Fprintf(v.w, "  [%d] %s: %s\n", item.Seq, item.Kind, value(item.Text)); err != nil {
		return err
	}
	if item.Truncated {
		_, err := fmt.Fprintf(v.w, "  [cut; %d bytes before cut; read: %s]\n", item.OriginalBytes, commandValue(item.ReadCommand))
		return err
	}
	return nil
}
func (v *renderer) endTurn(noReply bool) error {
	if v.json {
		_, err := fmt.Fprintf(v.w, "],\"no_reply\":%v}", noReply)
		return err
	}
	if noReply {
		_, err := io.WriteString(v.w, "  no reply\n")
		return err
	}
	return nil
}
func (v *renderer) end(changed bool, counts map[string]int) error {
	if v.json {
		if _, err := io.WriteString(v.w, `],"redactions":`); err != nil {
			return err
		}
		if err := json.NewEncoder(v.w).Encode(counts); err != nil {
			return err
		}
		_, err := fmt.Fprintf(v.w, `,"changed":%v}`, changed)
		return err
	}
	if changed {
		if _, err := io.WriteString(v.w, "session changed while reading\n"); err != nil {
			return err
		}
	}
	// A JSON encoding keeps map keys sorted in text too.
	if _, err := io.WriteString(v.w, "redactions: "); err != nil {
		return err
	}
	return json.NewEncoder(v.w).Encode(counts)
}
func value(s *string) string {
	if s == nil {
		return "unknown"
	}
	return *s
}
func commandValue(s *string) string {
	if s == nil {
		return "hidden (use --raw)"
	}
	return *s
}

// writeWindow renders an already selected session. Cancellation is checked at
// item boundaries, including inside a lone oversized turn; it does not trigger
// another read or retry once output has started.
func writeWindow(ctx context.Context, w io.Writer, selected selection, o Options) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	header, counts := prepareHeader(selected.detail, o)
	v := renderer{w: w, json: o.JSON}
	if err := v.begin(header, selected.omitted); err != nil {
		return err
	}
	for _, t := range selected.turns {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := v.beginTurn(t.Turn); err != nil {
			return err
		}
		for _, item := range t.Items {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := v.item(item); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := v.endTurn(t.NoReply); err != nil {
			return err
		}
		merge(counts, t.counts)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return v.end(selected.changed, counts)
}
