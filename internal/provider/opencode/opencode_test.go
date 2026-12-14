package opencode

import (
	"context"

	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/providertest"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
)

func ref(f *fixture, id string) model.SourceRef {
	return model.SourceRef{Agent: Agent, Path: f.dbPath(), Unit: id}
}

func parse(t *testing.T, p *Provider, r model.SourceRef) model.Batch {
	t.Helper()
	res, err := p.Parse(context.Background(), r, nil, provider.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if res.More || res.Reset || res.Next != nil {
		t.Fatalf("replace unit returned More=%v Reset=%v Next=%v", res.More, res.Reset, res.Next)
	}
	return res.Batch
}

func dump(t *testing.T, f *fixture) storetest.Snapshot {
	t.Helper()
	p, st := f.provider(t), testkit.TempStore(t)
	inv, err := p.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range inv.Units {
		providertest.Drain(t, p, u.Ref, st)
	}
	return storetest.Dump(t, st)
}

func TestParseBuildsTurnsFromUserAssistantAndIdleMessages(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	b := parse(t, f.provider(t), ref(f, "session-main"))
	providertest.Golden(t, "testdata/conversation.golden.json", b)

	if len(b.Turns) != 3 {
		t.Fatalf("turns %+v", b.Turns)
	}
	first, second, last := b.Turns[0], b.Turns[1], b.Turns[2]
	if first.End != model.TurnCompleted || *first.NativeID != "msg-01" || *first.Model != "model-a" || first.EndedAt == nil {
		t.Errorf("first turn %+v", first)
	}
	if second.End != model.TurnError || *second.Model != "model-b" {
		t.Errorf("a failed idle outcome ends the turn with an error: %+v", second)
	}
	if last.End != model.TurnOpen || last.EndedAt != nil {
		t.Errorf("the last turn without an idle message is open: %+v", last)
	}
	var kinds []model.ItemKind
	for _, it := range b.Items {
		if it.TurnSeq == 1 {
			kinds = append(kinds, it.Kind)
		}
	}
	want := []model.ItemKind{model.ItemUserMessage, model.ItemReasoning, model.ItemAssistantMessage, model.ItemToolCall, model.ItemToolResult, model.ItemToolCall, model.ItemToolResult, model.ItemAssistantMessage}
	if !slices.Equal(kinds, want) {
		t.Errorf("turn 1 items %v, want %v", kinds, want)
	}
	for _, it := range b.Items {
		if it.Kind == model.ItemReasoning && (it.Text != nil || it.Bytes != int64(len("c2VjcmV0"))) {
			t.Errorf("encrypted reasoning keeps only its length: %+v", it)
		}
	}
	final := map[int]storetest.ToolCall{}
	for _, c := range storetest.CallsOf(b.Items) {
		final[c.ItemSeq] = c
	}
	if c := final[3]; c.Name != "read" || *c.Args != `{"path":"/work/example/plan.md"}` || *c.ResultSeq != 4 || !*c.OK {
		t.Errorf("completed tool %+v", c)
	}
	if c := final[5]; c.OK == nil || *c.OK {
		t.Errorf("an error status is a failed tool: %+v", c)
	}
	if len(b.Usage) != 2 || b.Usage[0].Key != "msg-02" || *b.Usage[0].CacheRead != 64 || *b.Usage[1].CacheWrite != 16 {
		t.Errorf("usage %+v", b.Usage)
	}
	if len(b.Titles) != 1 || b.Titles[0].Title != "Example task" || *b.Sessions[0].Cwd != "/work/example" || *b.Sessions[0].AgentVersion != "2.3.0" {
		t.Errorf("session %+v titles %+v", b.Sessions, b.Titles)
	}
	if len(b.Diagnostics) != 0 {
		t.Errorf("diagnostics %+v", b.Diagnostics)
	}
}

func TestAgentDataIsOnlyRead(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	dir := filepath.Dir(f.dbPath())
	stamp := func() map[string]time.Time {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]time.Time{}
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = info.ModTime()
		}
		return out
	}
	before := stamp()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	snap := dump(t, f)
	if len(snap.Sessions) != 2 {
		t.Fatalf("sessions %d", len(snap.Sessions))
	}
	after := stamp()
	if len(after) != len(before) {
		t.Fatalf("agent directory changed: %v -> %v", before, after)
	}
	for name, at := range before {
		if !after[name].Equal(at) {
			t.Errorf("%s modified", name)
		}
	}
}

func TestSnapshotsMatchTheCoverageDeclaration(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	produced := providertest.Produced(dump(t, f))
	cov := f.provider(t).Info().Coverage
	for _, field := range provider.Fields {
		s, ok := cov[field]
		if !ok {
			t.Errorf("%s is not declared", field)
		}
		if (s == provider.Captured) != produced[field] {
			t.Errorf("%s declared %d, produced %v", field, s, produced[field])
		}
	}
}

func TestSnapshotsKeepStoreInvariants(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	for _, c := range dump(t, f).Sessions {
		s := c.Session
		if s.RepoID != nil || (s.StartedAt != nil && s.LastActiveAt != nil && s.LastActiveAt.Before(*s.StartedAt)) {
			t.Errorf("session %+v", s)
		}
		kinds := map[[2]int]model.ItemKind{}
		for _, it := range c.Items {
			kinds[[2]int{it.TurnSeq, it.Seq}] = it.Kind
			if it.Text != nil && int64(len(*it.Text)) > it.Bytes {
				t.Errorf("item %d/%d longer than its bytes", it.TurnSeq, it.Seq)
			}
		}
		for _, call := range c.Calls() {
			if call.Name == "" || (call.ResultSeq != nil && kinds[[2]int{call.TurnSeq, *call.ResultSeq}] != model.ItemToolResult) {
				t.Errorf("tool call %+v", call)
			}
		}
	}
}
