package claudecode_test

import (
	"testing"

	"asx/internal/provider/providertest"
)

// A main transcript whose records carry another file's sessionId (a resumed
// or continued conversation written to a new file) is still its own session,
// named by its file. Otherwise the second file overwrites the first one's
// turns and items.
func TestEachMainFileIsItsOwnSession(t *testing.T) {
	continued := fixture(t, "main") // the same records, sessionId included, in another file
	c := providertest.FileCase{Name: "continued", Files: map[string]string{
		mainPath: fixture(t, "main"),
		".claude/projects/example/session-continued.jsonl": continued,
	}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	if len(snap.Sessions) != 2 {
		var ids []string
		for _, d := range snap.Sessions {
			ids = append(ids, d.Session.Key.NativeID)
		}
		t.Fatalf("sessions %v, want session-main and session-continued", ids)
	}
	for _, d := range snap.Sessions {
		if len(d.Turns) != 4 || len(d.Items) != 16 {
			t.Errorf("%s: %d turns, %d items", d.Session.Key.NativeID, len(d.Turns), len(d.Items))
		}
	}
}
