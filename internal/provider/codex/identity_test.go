package codex_test

import (
	"os"
	"testing"

	"asx/internal/provider/providertest"
)

const (
	parentID  = "11111111-1111-4111-8111-111111111111"
	childID   = "22222222-2222-4222-8222-222222222222"
	resumedID = "33333333-3333-4333-8333-333333333333"
)

func identityCase(t testing.TB) providertest.FileCase {
	t.Helper()
	files := map[string]string{}
	for name, id := range map[string]string{"fork-parent": parentID, "fork-child": childID, "resumed": resumedID} {
		b, err := os.ReadFile("testdata/" + name + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		files[".codex/sessions/2026/01/03/rollout-2026-01-03T00-00-00-"+id+".jsonl"] = string(b)
	}
	return providertest.FileCase{Name: "identity", Files: files}
}
