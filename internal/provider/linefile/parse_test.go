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

func TestIdentifyStopsAtTheFirstFinalIdentityOfTheParsingMachine(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: file(t, "cwd=/work/a\nparent=p\n")}
	got, err := linefile.Identify(context.Background(), ref, linefile.Options{}, counter{})
	if err != nil || got.Cwd != "/work/a" || got.ParentID != "" || got.Session.NativeID != "s" {
		t.Fatalf("Identify = %+v, %v", got, err)
	}
}

func TestIdentifyFallsBackToTheTentativeIdentityAtTheBound(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: file(t, "parent=p\nok\n")}
	got, err := linefile.Identify(context.Background(), ref, linefile.Options{}, counter{})
	if err != nil || got.ParentID != "p" || got.Cwd != "" {
		t.Fatalf("Identify = %+v, %v", got, err)
	}
	ref = model.SourceRef{Agent: "fake", Path: file(t, "ok\nok\n")}
	if _, err := linefile.Identify(context.Background(), ref, linefile.Options{}, counter{}); !errors.Is(err, provider.ErrProjectUnknown) {
		t.Fatalf("no identity: %v", err)
	}
}

func TestParseRecordsLineErrorsAsBadRecords(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: file(t, "ok\nbad\nok\n")}
	res, err := linefile.Parse(context.Background(), ref, nil, provider.Limits{MaxBytes: 1 << 20}, linefile.Options{}, counter{})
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

func TestParseReportsKindsOutsideTheCatalogAndFlushesTheRecorder(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: file(t, "say=hi\nnew=x\nnew=y\nbad\n")}
	cat := linefile.Catalog{Kind: func([]byte) (string, bool) { return "", false }, Roles: map[string]linefile.Role{"say": linefile.Handled}}
	res, err := linefile.Parse(context.Background(), ref, nil, provider.Limits{}, linefile.Options{Catalog: cat}, counter{})
	if err != nil {
		t.Fatal(err)
	}
	b := res.Batch
	if len(b.Sessions) != 1 || len(b.Turns) != 1 || len(b.Items) != 1 || *b.Items[0].Text != "hi" {
		t.Fatalf("rows %+v", b)
	}
	if len(b.Diagnostics) != 2 || b.Diagnostics[0].Key != linefile.UnknownKey("new") || b.Diagnostics[1].Code != model.DiagnosticBadRecord || b.Diagnostics[0].Source != ref {
		t.Fatalf("diagnostics %+v", b.Diagnostics)
	}
}

func TestParseResetsAnInconsistentRecorder(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: file(t, "say=hi\n")}
	first, err := linefile.Parse(context.Background(), ref, nil, provider.Limits{}, linefile.Options{}, counter{})
	if err != nil {
		t.Fatal(err)
	}
	var s counted
	if !linefile.Decode(first.Next, &s) {
		t.Fatal("cursor does not decode")
	}
	s.Current = 5
	cur, err := linefile.Encode(&s)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := linefile.Parse(context.Background(), ref, cur, provider.Limits{}, linefile.Options{}, counter{}); err != nil || !res.Reset {
		t.Fatalf("parse %+v %v", res, err)
	}
}
