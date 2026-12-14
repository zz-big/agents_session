package linefile_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type counted struct {
	linefile.Recording
	Lines int
}

type counter struct{}

func (counter) Start(model.SourceRef) (*counted, error) {
	return &counted{Recording: linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: "fake", NativeID: "s"})}}, nil
}
func (counter) Resume(s *counted) bool { return s.Lines >= 0 }
func (counter) Decode(line []byte) (string, string, error) {
	text := strings.TrimSuffix(string(line), "\n")
	if text == "bad" {
		return "", "", errors.New("not a record")
	}
	kind, _, _ := strings.Cut(text, "=")
	return text, kind, nil
}
func (counter) Translate(_ linefile.Location, s *counted, text string) error {
	s.Lines++
	switch kind, value, _ := strings.Cut(text, "="); kind {
	case "cwd":
		s.SetCwd(value)
		s.Settle()
	case "parent":
		s.SetParent(value)
	case "say":
		seq := s.Open(nil)
		s.Add(seq, model.ItemAssistantMessage, value, 0, nil)
	}
	return nil
}

func TestParseResetsACursorWrittenForAnotherSource(t *testing.T) {
	content := "ok\nok\n"
	ref := model.SourceRef{Agent: "fake", Path: file(t, content)}
	first, err := linefile.Parse(context.Background(), ref, nil, provider.Limits{MaxBytes: 1 << 20}, linefile.Options{}, counter{})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := linefile.Parse(context.Background(), ref, first.Next, provider.Limits{MaxBytes: 1 << 20}, linefile.Options{}, counter{}); err != nil || res.Reset {
		t.Fatalf("same source: %+v, %v", res, err)
	}
	other := model.SourceRef{Agent: "fake", Path: file(t, content)}
	if res, err := linefile.Parse(context.Background(), other, first.Next, provider.Limits{MaxBytes: 1 << 20}, linefile.Options{}, counter{}); err != nil || !res.Reset {
		t.Fatalf("other source: %+v, %v", res, err)
	}
}
