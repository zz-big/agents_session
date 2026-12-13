package codex_test

import (
	"os"
	"testing"
	"time"

	"asx/internal/model"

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
		fileCase(t, "outcomes", ".codex/sessions/2026/01/05/rollout-outcomes.jsonl"))
}

func TestCoverageMatchesFixtures(t *testing.T) {
	providertest.Coverage(t, factory, coverageCases(t))
}

func TestOutcomesFixtureEndsInErrorAndTimesTheCommand(t *testing.T) {
	c := fileCase(t, "outcomes", ".codex/sessions/2026/01/05/rollout-outcomes.jsonl")
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Turns) != 1 || d.Turns[0].End != model.TurnError {
		t.Fatalf("turns %+v", d.Turns)
	}
	if len(d.ToolCalls) != 1 || d.ToolCalls[0].Duration == nil || *d.ToolCalls[0].Duration != 1500*time.Millisecond {
		t.Fatalf("tool calls %+v", d.ToolCalls)
	}
}
