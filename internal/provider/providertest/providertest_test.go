package providertest

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
	"asx/internal/store"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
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
		res := provider.ParseResult{Next: model.Cursor("next"), Batch: model.Batch{Diagnostics: []model.Diagnostic{{Source: tc.source, Key: "1", Code: model.DiagnosticBadRecord}}}}
		problem := resultProblem(ref, res, nil)
		if (problem == "") != tc.ok || (!tc.ok && !strings.Contains(problem, "diagnostic")) {
			t.Errorf("%s: problem %q", tc.name, problem)
		}
	}
}

func TestDiagnosticsMustCarryAKnownCode(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: "/Users/me/.fake/a.log"}
	for _, code := range []model.DiagnosticCode{"", "made_up"} {
		res := provider.ParseResult{Next: model.Cursor("next"), Batch: model.Batch{Diagnostics: []model.Diagnostic{{Source: ref, Key: "1", Code: code}}}}
		if problem := resultProblem(ref, res, nil); !strings.Contains(problem, "unknown code") {
			t.Errorf("code %q: problem %q", code, problem)
		}
	}
}

func TestEveryFieldHasAProducedPredicate(t *testing.T) {
	for _, f := range provider.Fields {
		if produces[f] == nil {
			t.Errorf("no predicate for %s", f)
		}
	}
	if len(produces) != len(provider.Fields) {
		t.Errorf("%d predicates for %d fields", len(produces), len(provider.Fields))
	}
}

func TestCoverageFlagsUndeclaredUnproducedAndUndeclaredCapture(t *testing.T) {
	cov := provider.Coverage{}
	for _, f := range provider.Fields {
		cov[f] = provider.Absent
	}
	cov[provider.TurnModel] = provider.Captured
	delete(cov, provider.SessionCwd)
	problems := coverageProblems(cov, map[provider.Field]bool{provider.ToolOK: true})
	want := []string{
		"session.cwd is not declared",
		"tool.ok is produced by a fixture but not declared captured",
		"turn.model is declared captured but no fixture produces it",
	}
	if strings.Join(problems, "\n") != strings.Join(want, "\n") {
		t.Fatalf("problems:\n%s", strings.Join(problems, "\n"))
	}
}

func TestInvariantsFlagRepoIDTruncatedMessagesAndDanglingResults(t *testing.T) {
	key := model.SessionKey{Agent: "fake", NativeID: "s"}
	text := "short"
	repo := "example.com/team/project"
	result := 3
	early, late := time.Unix(10, 0), time.Unix(5, 0)
	snap := storetest.Snapshot{Sessions: []storetest.Content{{
		SessionDetail: store.SessionDetail{Session: model.Session{Key: key, RepoID: &repo, StartedAt: &early, LastActiveAt: &late}},
		Items: []model.Item{
			{Session: key, Seq: 0, Kind: model.ItemUserMessage, Text: &text, Bytes: 99},
			{Session: key, Seq: 1, Kind: model.ItemToolResult, Text: &text, Bytes: 1},
		},
		ToolCalls: []model.ToolCall{{Session: key, ItemSeq: 2, ResultItemSeq: &result}},
	}}}
	got := strings.Join(invariantProblems(snap), "\n")
	for _, want := range []string{"RepoID", "last active", "of kind user_message is shorter", "text is longer", "has no name", "result 3 is not a tool_result"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

type misowned struct{ *testkit.Provider }

func (p misowned) DescribeProject(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	d, err := p.Provider.DescribeProject(ctx, ref)
	d.Session.NativeID = "someone-else"
	return d, err
}

func TestOwnershipCheckCatchesADescriptionThatDisagreesWithTheParse(t *testing.T) {
	home := t.TempDir()
	fake := testkit.NewProvider(home)
	path := filepath.Join(fake.Root(), "a.log")
	if err := os.MkdirAll(fake.Root(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refs := map[string]model.SourceRef{path: {Agent: testkit.Agent, Path: path}}
	if err := ownershipConflict(context.Background(), t.TempDir(), fake, refs); err != nil {
		t.Fatalf("agreeing provider: %v", err)
	}
	if err := ownershipConflict(context.Background(), t.TempDir(), misowned{fake}, refs); !errors.Is(err, projects.ErrConflict) {
		t.Fatalf("disagreeing provider: %v", err)
	}
}

func TestCatalogFlagsUnregisteredUnprovenAndUnreportedKinds(t *testing.T) {
	check := CatalogCheck{
		Catalog: linefile.Catalog{
			Kind:  func(line []byte) (string, bool) { return string(line), len(line) > 0 },
			Roles: map[string]linefile.Role{"a": linefile.Handled, "b": linefile.Handled, "x/*": linefile.Handled, "y/*": linefile.Ignored},
		},
		Applies: func(rel string) bool { return rel != "skip" },
		Unknown: []string{"new", "silent"},
	}
	cases := []FileCase{{Name: "c", Files: map[string]string{"f": "a\ny/z\nstray\nnew\nsilent", "skip": "other"}}}
	snaps := []storetest.Snapshot{{Diagnostics: []model.Diagnostic{{Key: linefile.UnknownKey("new"), Code: model.DiagnosticUnknownRecord}}}}
	got := catalogProblems(cases, snaps, check)
	want := []string{
		`c: f line 3 has kind "stray", which is not in the catalog`,
		`handled kind "b" appears in no fixture`,
		`unknown kind "silent" needs a fixture that reports it as unknown_record`,
		`wildcard "x/*" must be ignored; list handled kinds one by one`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("problems:\n%s", strings.Join(got, "\n"))
	}
}

func TestTurnEndsMayOnlyMoveFromOpenToUnknownToFinal(t *testing.T) {
	at := time.Unix(1, 0)
	turn := func(e model.TurnEnd, ended *time.Time) model.Turn { return model.Turn{End: e, EndedAt: ended} }
	for _, tc := range []struct {
		prev, next model.Turn
		ok         bool
	}{
		{turn(model.TurnOpen, nil), turn(model.TurnUnknown, nil), true},
		{turn(model.TurnUnknown, nil), turn(model.TurnInterrupted, &at), true},
		{turn(model.TurnOpen, nil), turn(model.TurnCompleted, &at), true},
		{turn(model.TurnCompleted, &at), turn(model.TurnCompleted, &at), true},
		{turn(model.TurnUnknown, nil), turn(model.TurnOpen, nil), false},
		{turn(model.TurnCompleted, &at), turn(model.TurnOpen, nil), false},
		{turn(model.TurnCompleted, &at), turn(model.TurnInterrupted, &at), false},
		{turn(model.TurnCompleted, &at), turn(model.TurnCompleted, nil), false},
	} {
		if got := turnEndProblem(tc.prev, tc.next) == ""; got != tc.ok {
			t.Errorf("%s -> %s: ok = %v", tc.prev.End, tc.next.End, got)
		}
	}
}
