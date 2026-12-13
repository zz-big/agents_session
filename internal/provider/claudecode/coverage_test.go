package claudecode_test

import (
	"testing"

	"asx/internal/provider/claudecode"
	"asx/internal/provider/providertest"
)

func coverageCases(t testing.TB) []providertest.FileCase {
	out := cases(t)
	for _, name := range []string{"legacy", "input-images", "queued", "ancestry", "late-interruption"} {
		out = append(out, providertest.FileCase{Name: name, Files: map[string]string{".claude/projects/example/session-" + name + ".jsonl": fixture(t, name)}})
	}
	return out
}

func TestCatalogMatchesFixtures(t *testing.T) {
	providertest.Catalog(t, factory, coverageCases(t), providertest.CatalogCheck{
		Catalog: claudecode.Catalog,
		Applies: func(string) bool { return true },
		Unknown: []string{"future-metadata"},
	})
}

func TestCoverageMatchesFixtures(t *testing.T) {
	providertest.Coverage(t, factory, coverageCases(t))
}
