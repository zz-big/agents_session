package linefile_test

import (
	"context"
	"errors"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

type counted struct {
	linefile.Checkpoint
	Lines int
}

type counter struct{}

func (counter) Start(model.SourceRef) (*counted, error)   { return &counted{}, nil }
func (counter) Resume(_ model.SourceRef, s *counted) bool { return s.Lines >= 0 }
func (counter) Line(_ model.SourceRef, s *counted, _ int64, line []byte, _ *model.Batch) error {
	if string(line) == "bad\n" || string(line) == "bad" {
		return errors.New("not a record")
	}
	s.Lines++
	return nil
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
