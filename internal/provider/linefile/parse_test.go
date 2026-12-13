package linefile_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

type counted struct {
	linefile.Checkpoint
	Lines   int
	Session model.Session
	Final   bool
}

type counter struct{}

func (counter) Start(model.SourceRef) (*counted, error)   { return &counted{}, nil }
func (counter) Resume(_ model.SourceRef, s *counted) bool { return s.Lines >= 0 }
func (counter) Line(_ model.SourceRef, s *counted, _ int64, line []byte, _ *model.Batch) error {
	text := strings.TrimSuffix(string(line), "\n")
	if text == "bad" {
		return errors.New("not a record")
	}
	s.Lines++
	switch {
	case len(text) > 4 && text[:4] == "cwd=":
		s.Session = model.Session{Key: model.SessionKey{Agent: "fake", NativeID: "s"}, Cwd: &[]string{text[4:]}[0]}
		s.Final = true
	case len(text) > 7 && text[:7] == "parent=":
		s.Session = model.Session{Key: model.SessionKey{Agent: "fake", NativeID: "s"}, ParentID: &[]string{text[7:]}[0]}
	}
	return nil
}

func (counter) Identity(s *counted) (model.Session, bool) { return s.Session, s.Final }

func TestIdentifyStopsAtTheFirstFinalIdentityOfTheParsingMachine(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: file(t, "parent=p\ncwd=/work/a\ncwd=/work/b\n")}
	got, err := linefile.Identify(context.Background(), ref, nil, counter{})
	if err != nil || got.Cwd != "/work/a" || got.ParentID != "" || got.Session.NativeID != "s" {
		t.Fatalf("Identify = %+v, %v", got, err)
	}
}

func TestIdentifyFallsBackToTheTentativeIdentityAtTheBound(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: file(t, "parent=p\nok\n")}
	got, err := linefile.Identify(context.Background(), ref, nil, counter{})
	if err != nil || got.ParentID != "p" || got.Cwd != "" {
		t.Fatalf("Identify = %+v, %v", got, err)
	}
	ref = model.SourceRef{Agent: "fake", Path: file(t, "ok\nok\n")}
	if _, err := linefile.Identify(context.Background(), ref, nil, counter{}); !errors.Is(err, provider.ErrProjectUnknown) {
		t.Fatalf("no identity: %v", err)
	}
}

func TestParseRecordsLineErrorsAsBadRecordsWithoutAFinisher(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: file(t, "ok\nbad\nok\n")}
	res, err := linefile.Parse(context.Background(), ref, nil, provider.Limits{MaxBytes: 1 << 20}, nil, counter{})
	if err != nil {
		t.Fatal(err)
	}
	d := res.Batch.Diagnostics
	if len(d) != 1 || d[0].Key != "3" || d[0].Code != model.DiagnosticBadRecord || d[0].Message != "not a record" || d[0].Source != ref {
		t.Fatalf("diagnostics %+v", d)
	}
	var s counted
	if !linefile.Decode(res.Next, &s) || s.Lines != 2 {
		t.Fatalf("state %+v", s)
	}
}

func TestParseResetsACursorWrittenForAnotherSource(t *testing.T) {
	content := "ok\nok\n"
	ref := model.SourceRef{Agent: "fake", Path: file(t, content)}
	first, err := linefile.Parse(context.Background(), ref, nil, provider.Limits{MaxBytes: 1 << 20}, nil, counter{})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := linefile.Parse(context.Background(), ref, first.Next, provider.Limits{MaxBytes: 1 << 20}, nil, counter{}); err != nil || res.Reset {
		t.Fatalf("same source: %+v, %v", res, err)
	}
	other := model.SourceRef{Agent: "fake", Path: file(t, content)}
	if res, err := linefile.Parse(context.Background(), other, first.Next, provider.Limits{MaxBytes: 1 << 20}, nil, counter{}); err != nil || !res.Reset {
		t.Fatalf("other source: %+v, %v", res, err)
	}
}
