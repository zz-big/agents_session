package codex_test

import (
	"os"

	"testing"

	"asx/internal/provider/providertest"
)

func fileCase(t testing.TB, name, rel string) providertest.FileCase {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return providertest.FileCase{Name: name, Files: map[string]string{rel: string(b)}}
}

func coverageCases(t testing.TB) []providertest.FileCase {
	titled := cases(t)[0]
	for path, content := range indexCase(t).Files {
		titled.Files[path] = content
	}
	titled.Name = "titled"
	return append(cases(t), titled, identityCase(t), externalImageCase(t),
		fileCase(t, "late", ".codex/sessions/2026/01/04/rollout-late.jsonl"),
		fileCase(t, "diverge", ".codex/sessions/2026/01/02/rollout-diverge.jsonl"),
		fileCase(t, "gap", ".codex/sessions/2026/01/03/rollout-gap.jsonl"),
		fileCase(t, "outcomes", ".codex/sessions/2026/01/05/rollout-outcomes.jsonl"),
		fileCase(t, "tools", ".codex/sessions/2026/01/06/rollout-tools.jsonl"), imagesCase(t))
}

func imagesCase(t testing.TB) providertest.FileCase {
	return fileCase(t, "images", ".codex/sessions/2026/01/07/rollout-images.jsonl")
}

func TestSuite(t *testing.T) {
	providertest.Suite{
		New:      factory,
		Contract: append(cases(t), indexCase(t), externalImageCase(t), imagesCase(t)),
		Golden:   []providertest.FileCase{imagesCase(t), identityCase(t)},
		Coverage: coverageCases(t),
		Unknown:  []string{"event_msg/item_completed/Extension/future.extension"},
	}.Run(t)
}
