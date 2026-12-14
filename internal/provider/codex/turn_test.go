package codex

import "testing"

func TestSeenItemsAreScopedToTheirTurn(t *testing.T) {
	var seen seenItems
	seen.mark(1, "i1")
	if !seen.has(1, "i1") || seen.has(2, "i1") || seen.has(1, "i2") {
		t.Fatalf("seen %v", seen)
	}
}
