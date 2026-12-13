package kimi_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/kimi"
	"asx/internal/provider/providertest"
)

func writeHome(t *testing.T, home string, files map[string]string) {
	t.Helper()
	for path, data := range files {
		full := filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func bump(t *testing.T, home, path string, by time.Duration) {
	t.Helper()
	full := filepath.Join(home, path)
	info, err := os.Stat(full)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, info.ModTime().Add(by), info.ModTime().Add(by)); err != nil {
		t.Fatal(err)
	}
}

func stateRef(home, id string) model.SourceRef {
	return model.SourceRef{Agent: kimi.Agent, Path: filepath.Join(home, root+id+"/state.json")}
}

func titles(t *testing.T, p provider.Provider, ref model.SourceRef) []model.SessionTitle {
	t.Helper()
	res, err := p.Parse(context.Background(), ref, nil, provider.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Batch.Titles
}

func stat(t *testing.T, p provider.Provider, ref model.SourceRef) provider.Unit {
	t.Helper()
	u, err := p.Stat(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestTitleRunsAreNotSources(t *testing.T) {
	home := t.TempDir()
	writeHome(t, home, cases(t)[0].Files)
	inv, err := kimi.New(home).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range inv.Units {
		if strings.Contains(u.Ref.Path, "/ctitle-") {
			t.Errorf("title run file %s is a source", u.Ref.Path)
		}
	}
	if len(inv.Units) != 2 {
		t.Errorf("units %+v, want the conversation's wire and state", inv.Units)
	}
}

func TestConversationStateTakesTheTitleOfALaterTitleRun(t *testing.T) {
	home := t.TempDir()
	writeHome(t, home, session("conv-main", providertest.Fixture(t, "main"), workDirState))
	p := kimi.New(home)
	ref := stateRef(home, "conv-main")
	before := stat(t, p, ref)
	if got := titles(t, p, ref); len(got) != 0 {
		t.Fatalf("titles before the run %+v", got)
	}
	writeHome(t, home, session("ctitle-main", providertest.Fixture(t, "title"), mainRun))
	if r := p.Route(filepath.Join(home, root+"ctitle-main/agents/main/wire.jsonl")); !slices.Contains(r.Refs, ref) {
		t.Errorf("title run event routes to %+v, want the conversation state", r.Refs)
	}
	if r := p.Route(filepath.Join(home, root+"ctitle-main/state.json")); !slices.Contains(r.Refs, ref) {
		t.Errorf("title run state event routes to %+v, want the conversation state", r.Refs)
	}
	if after := stat(t, p, ref); after.Fingerprint == before.Fingerprint {
		t.Error("a new title run must change the conversation state fingerprint")
	}
	got := titles(t, p, ref)
	if len(got) != 1 || got[0].Title != "Parser walkthrough" || got[0].Session.NativeID != "conv-main" {
		t.Errorf("titles %+v", got)
	}
}

func TestConversationStateFindsItsTitleRunWhenTheKeyChangesLater(t *testing.T) {
	home := t.TempDir()
	other := strings.Replace(workDirState, "key-main", "key-other", 1)
	writeHome(t, home, with(session("conv-main", providertest.Fixture(t, "main"), other), session("ctitle-main", providertest.Fixture(t, "title"), mainRun)))
	p := kimi.New(home)
	ref := stateRef(home, "conv-main")
	if got := titles(t, p, ref); len(got) != 0 {
		t.Fatalf("titles under another key %+v", got)
	}
	writeHome(t, home, map[string]string{root + "conv-main/state.json": workDirState})
	got := titles(t, p, ref)
	if len(got) != 1 || got[0].Title != "Parser walkthrough" {
		t.Errorf("titles %+v", got)
	}
}

func TestLatestTitleRunWinsWhenSeveralNameOneConversation(t *testing.T) {
	home := t.TempDir()
	later := strings.ReplaceAll(strings.ReplaceAll(providertest.Fixture(t, "title"), "Parser ", "Lexer "), `"time":1767229209000`, `"time":1767329209000`)
	writeHome(t, home, with(
		session("conv-main", providertest.Fixture(t, "main"), workDirState),
		session("ctitle-b", providertest.Fixture(t, "title"), mainRun),
		session("ctitle-a", later, mainRun),
	))
	got := titles(t, kimi.New(home), stateRef(home, "conv-main"))
	if len(got) != 1 || got[0].Title != "Lexer walkthrough" {
		t.Errorf("titles %+v", got)
	}
}

func TestTitleRunStampCoversOnlyItsProject(t *testing.T) {
	home := t.TempDir()
	otherRoot := strings.Replace(root, "wd_example_0000", "wd_other_0000", 1)
	writeHome(t, home, with(session("conv-main", providertest.Fixture(t, "main"), workDirState), map[string]string{otherRoot + "ctitle-x/state.json": mainRun}))
	p := kimi.New(home)
	ref := stateRef(home, "conv-main")
	before := stat(t, p, ref)
	bump(t, home, otherRoot+"ctitle-x/state.json", time.Second)
	if r := p.Route(filepath.Join(home, otherRoot+"ctitle-x/state.json")); slices.Contains(r.Refs, ref) {
		t.Errorf("another project's title run routes to %+v", r.Refs)
	}
	if after := stat(t, p, ref); after.Fingerprint != before.Fingerprint {
		t.Error("another project's title run must not change the fingerprint")
	}
}
