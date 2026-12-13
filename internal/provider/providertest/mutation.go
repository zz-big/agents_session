package providertest

import (
	"context"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
)

const maxMutationPositions = 64

func eachMutation(valid model.Cursor, fn func(model.Cursor) bool) {
	for _, g := range []string{"x", "\x00\xff", "-1"} {
		if !fn(model.Cursor(g)) {
			return
		}
	}
	for _, i := range samplePositions(len(valid)) {
		var muts []model.Cursor
		if i > 0 && i < len(valid) {
			muts = append(muts, append(model.Cursor(nil), valid[:i]...))
		}
		if i < len(valid) {
			m := append(model.Cursor(nil), valid...)
			m[i] ^= 0x01
			muts = append(muts, m)
		}
		for _, ins := range []string{"-", "99999999999"} {
			muts = append(muts, append(append(append(model.Cursor(nil), valid[:i]...), ins...), valid[i:]...))
		}
		for _, m := range muts {
			if !fn(m) {
				return
			}
		}
	}
}

func samplePositions(n int) []int {
	if n+1 <= maxMutationPositions {
		out := make([]int, n+1)
		for i := range out {
			out[i] = i
		}
		return out
	}
	out := make([]int, maxMutationPositions)
	for k := range out {
		out[k] = k * n / (maxMutationPositions - 1)
	}
	return out
}

func checkCursor(t *testing.T, p provider.Provider, ref model.SourceRef, cur model.Cursor) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Parse panicked on cursor %q: %v", cur, r)
		}
	}()
	res, err := p.Parse(context.Background(), ref, cur, provider.Limits{})
	if err != nil {
		t.Fatalf("Parse returned an error for cursor %q (want Reset or data): %v", cur, err)
	}
	checkResult(t, ref, res, cur)
}
