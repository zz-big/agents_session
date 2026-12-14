package providertest

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
	"asx/internal/store"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
)

func TestMutationCountIsBoundedForLargeCursors(t *testing.T) {
	valid := model.Cursor(bytes.Repeat([]byte("a"), 1<<20))
	n := 0
	eachMutation(valid, func(model.Cursor) bool { n++; return true })
	if limit := 3 + 4*maxMutationPositions; n > limit {
		t.Fatalf("%d mutations for a 1MB cursor, want at most %d", n, limit)
	}
}

func TestMutationsCoverSmallCursorsFully(t *testing.T) {
	valid := model.Cursor("v1:5")
	seen := map[string]bool{}
	eachMutation(valid, func(m model.Cursor) bool { seen[string(m)] = true; return true })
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
		res := provider.ParseResult{Next: model.Cursor("next"), Batch: model.Batch{Diagnostics: []model.Diagnostic{{Source: tc.source, Key: "1", Code: model.DiagnosticBadRecord, Message: "m"}}}}
		problem := resultProblem(ref, res, nil)
		if (problem == "") != tc.ok || (!tc.ok && !strings.Contains(problem, "diagnostic")) {
			t.Errorf("%s: problem %q", tc.name, problem)
		}
	}
}

func TestBatchesMustMeetTheCaptureSpec(t *testing.T) {
	ref := model.SourceRef{Agent: "fake", Path: "/Users/me/.fake/a.log"}
	key := model.SessionKey{Agent: "fake", NativeID: "s"}
	for name, b := range map[string]model.Batch{
		"unknown diagnostic code":   {Diagnostics: []model.Diagnostic{{Source: ref, Key: "1", Code: "made_up", Message: "m"}}},
		"user message without text": {Items: []model.Item{{Session: key, Kind: model.ItemUserMessage}}},
		"tool call without a name":  {Items: []model.Item{{Session: key, Kind: model.ItemToolCall, Call: &model.Call{}}}},
	} {
		res := provider.ParseResult{Next: model.Cursor("next"), Batch: b}
		if problem := resultProblem(ref, res, nil); !strings.Contains(problem, "capture spec") {
			t.Errorf("%s: problem %q", name, problem)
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
	early, late := time.Unix(10, 0), time.Unix(5, 0)
	snap := storetest.Snapshot{Sessions: []storetest.Content{{
		SessionDetail: store.SessionDetail{Session: model.Session{Key: key, RepoID: &repo, StartedAt: &early, LastActiveAt: &late}},
		Items: []model.Item{
			{Session: key, Seq: 0, Kind: model.ItemUserMessage, Text: &text, Bytes: 99},
			{Session: key, Seq: 1, Kind: model.ItemToolResult, Text: &text, Bytes: 1, Result: &model.Result{CallSeq: 3}},
		},
	}}}
	got := strings.Join(invariantProblems(snap), "\n")
	for _, want := range []string{"RepoID", "last active", "of kind user_message is shorter", "text is longer", "links to 3, which is not a tool_call"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

type misowned struct{ *testkit.Provider }

func (p misowned) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	d, err := p.Provider.Identify(ctx, ref)
	d.Session.NativeID = "someone-else"
	return d, err
}

func TestOwnershipCheckCatchesAnIdentityThatDisagreesWithTheParse(t *testing.T) {
	home := t.TempDir()
	fake := testkit.NewProvider(home)
	path := filepath.Join(fake.Root(), "a.log")
	if err := os.MkdirAll(fake.Root(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	u, err := fake.Stat(context.Background(), model.SourceRef{Agent: testkit.Agent, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if problem := ownershipProblem(t, fake, u); problem != "" {
		t.Fatalf("agreeing provider: %s", problem)
	}
	if problem := ownershipProblem(t, misowned{fake}, u); !strings.Contains(problem, "someone-else") {
		t.Fatalf("disagreeing provider: %q", problem)
	}
}

func TestCatalogFlagsUnregisteredUnprovenAndUnreportedKinds(t *testing.T) {
	check := single(linefile.Catalog{
		Kind:  func(line []byte) (string, bool) { return string(line), len(line) > 0 },
		Roles: map[string]linefile.Role{"a": linefile.Handled, "b": linefile.Handled, "x/*": linefile.Handled, "y/*": linefile.Ignored},
	}, func(rel string) bool { return rel != "skip" })
	cases := []FileCase{{Name: "c", Files: map[string]string{"f": "a\ny/z\nstray\nnew\nsilent", "skip": "other"}}}
	snaps := []storetest.Snapshot{{Diagnostics: []model.Diagnostic{{Key: linefile.UnknownKey("new"), Code: model.DiagnosticUnknownRecord}}}}
	got := catalogProblems(cases, snaps, check, []string{"new", "silent"})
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

type cataloged struct {
	provider.Provider
	catalogs []linefile.Catalog
}

func (c cataloged) Catalogs() []linefile.Catalog { return c.catalogs }

func (c cataloged) CatalogFor(model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	return linefile.Catalog{}, nil, false
}

func TestSuiteRejectsUnknownKindsForAProviderWithoutACatalog(t *testing.T) {
	declared := func(string) provider.Provider { return cataloged{catalogs: []linefile.Catalog{{}}} }
	bare := func(string) provider.Provider { return cataloged{} }
	cases := []FileCase{{Name: "c"}}
	for name, s := range map[string]Suite{
		"no factory":              {Contract: cases},
		"no cases":                {New: bare},
		"unknown without catalog": {New: bare, Contract: cases, Unknown: []string{"k"}},
	} {
		if len(s.problems(t.TempDir())) != 1 {
			t.Errorf("%s: problems %v", name, s.problems(t.TempDir()))
		}
	}
	for name, s := range map[string]Suite{
		"declared with unknown": {New: declared, Contract: cases, Unknown: []string{"k"}},
		"declared":              {New: declared, Contract: cases},
		"neither":               {New: bare, Contract: cases},
	} {
		if p := s.problems(t.TempDir()); len(p) != 0 {
			t.Errorf("%s: problems %v", name, p)
		}
	}
}
