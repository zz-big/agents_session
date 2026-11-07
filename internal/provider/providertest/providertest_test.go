package providertest

import (
	"bytes"
	"testing"

	"asx/internal/model"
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
