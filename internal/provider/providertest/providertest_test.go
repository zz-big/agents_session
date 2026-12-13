package providertest

import (
	"bytes"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
)

func TestMutationCountIsBoundedForLargeCursors(t *testing.T) {
	valid := model.Cursor(bytes.Repeat([]byte("a"), 1<<20))
	n := 0
	EachMutation(valid, func(model.Cursor) bool { n++; return true })
	if limit := 3 + 4*MaxMutationPositions; n > limit {
		t.Fatalf("%d mutations for a 1MB cursor, want at most %d", n, limit)
	}
}

func TestMutationsCoverSmallCursorsFully(t *testing.T) {
	valid := model.Cursor("v1:5")
	seen := map[string]bool{}
	EachMutation(valid, func(m model.Cursor) bool { seen[string(m)] = true; return true })
	for _, want := range []string{"v1:", "-v1:5", "v1:-5", "v1:599999999999"} {
		if !seen[want] {
			t.Errorf("mutation %q not generated", want)
		}
	}
}

func TestDiagnosticsMustNameTheParsedSource(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: "/Users/me/.fake/a.log"}
	other := model.SourceRef{Agent: "fake", Path: "/Users/me/.fake/b.log"}
	for _, tc := range []struct {
		name   string
		source model.SourceRef
		ok     bool
	}{{"parsed source", ref, true}, {"no source", model.SourceRef{}, false}, {"another source", other, false}} {
		res := provider.ParseResult{Next: model.Cursor("next"), Batch: model.Batch{Diagnostics: []model.Diagnostic{{Source: tc.source, Key: "1"}}}}
		problem := resultProblem(ref, res, nil)
		if (problem == "") != tc.ok || (!tc.ok && !strings.Contains(problem, "diagnostic")) {
			t.Errorf("%s: problem %q", tc.name, problem)
		}
	}
}
