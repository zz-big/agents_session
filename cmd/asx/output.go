package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// flushOf returns w's Flush when w buffers, so page walks surface an output
// failure before reading another page; unbuffered writers fail on Write.
func flushOf(w io.Writer) func() error {
	if f, ok := w.(interface{ Flush() error }); ok {
		return f.Flush
	}
	return func() error { return nil }
}
func writeJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(v)
}
func nextValue(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func display[T any](v *T) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprint(*v)
}
func localTime(t *time.Time, loc *time.Location) string {
	if t == nil {
		return "unknown"
	}
	return t.In(loc).Format("2006-01-02 15:04:05 MST")
}
func clipLine(s string, width int) string {
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count == width {
			return b.String() + "…"
		}
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}
func toolState(ok *bool) string {
	if ok == nil {
		return "pending"
	}
	if *ok {
		return "OK"
	}
	return "failed"
}
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'" }
func nextCommand(w io.Writer, o options, next string) {
	if next == "" {
		return
	}
	args := []string{o.command, "--cursor", next}
	literal := false
	for i := 0; i < len(o.rawArgs); i++ {
		a := o.rawArgs[i]
		if a == "--" {
			literal = true
		}
		if !literal && (a == "--cursor" || a == "-cursor") {
			i++
			continue
		}
		if !literal && (strings.HasPrefix(a, "--cursor=") || strings.HasPrefix(a, "-cursor=")) {
			continue
		}
		args = append(args, a)
	}
	fmt.Fprint(w, "next: asx")
	for _, a := range args {
		fmt.Fprint(w, " ", quote(a))
	}
	fmt.Fprintln(w)
}
