package claudecode_test

import (
	"testing"

	"asx/internal/provider/providertest"
)

func coverageCases(t testing.TB) []providertest.FileCase {
	out := cases(t)
	for _, name := range []string{"legacy", "input-images", "queued", "ancestry", "late-interruption"} {
		out = append(out, providertest.FileCase{Name: name, Files: map[string]string{".claude/projects/example/session-" + name + ".jsonl": providertest.Fixture(t, name)}})
	}
	return out
}

func TestSuite(t *testing.T) {
	cs := cases(t)
	providertest.Suite{New: factory, Contract: cs, Golden: cs, Coverage: coverageCases(t), Unknown: []string{"future-metadata", "attachment/unknown-inline"}}.Run(t)
}
