package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"asx/internal/model"
	"asx/internal/remote"
	"asx/internal/store"
	"asx/internal/testkit"
)

func remoteMachine(t *testing.T, projects []string) *remote.Client {
	t.Helper()
	st := testkit.TempStore(t)
	key := model.SessionKey{Agent: "codex", NativeID: "remote-a"}
	cwd, path, text := "/elsewhere/app/sub", "/elsewhere/app/notes.pdf", "remote prompt"
	batch := model.Batch{
		Sessions:    []model.Session{{Key: key, Cwd: &cwd}},
		Turns:       []model.Turn{{Session: key, Seq: 0, End: model.TurnCompleted}},
		Items:       []model.Item{{Session: key, TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: &text, Bytes: int64(len(text))}},
		Attachments: []model.Attachment{{Session: key, TurnSeq: 0, ItemSeq: 0, Kind: model.AttachmentDocument, MediaType: "application/pdf", Path: &path}},
	}
	if err := st.Apply(context.Background(), store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/fake/remote-a.jsonl"}}, batch); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(remote.Handler(remote.Source{Reader: st, Projects: func() []string { return projects }}, func(*http.Request) error { return nil }, func(err error) { t.Error(err) }))
	t.Cleanup(srv.Close)
	return remote.NewClient(srv.URL, srv.Client())
}

func machinesFixture(t *testing.T, hosts map[string]MachineReader, found []string) *Desktop {
	t.Helper()
	dial := func(host string) (MachineReader, error) {
		if r, ok := hosts[host]; ok {
			return r, nil
		}
		return nil, remote.Unreachable{Host: host, Reason: remote.NoAnswer}
	}
	d := desktopFixture(t)
	d.machines = NewMachines(t.TempDir(), d.machines.local, dial)
	d.remote = &fakeHost{machines: found}
	return d
}

func TestDesktopReadsAnotherMachineByItsOwnProjects(t *testing.T) {
	d := machinesFixture(t, map[string]MachineReader{"asx-studio": remoteMachine(t, []string{"/elsewhere/app"})}, nil)
	ctx := context.Background()
	if _, err := d.AddMachine(ctx, "asx-studio"); err != nil {
		t.Fatal(err)
	}
	projects, err := d.Projects(ctx, "asx-studio")
	if err != nil || !slices.Equal(projects.Selected, []string{"/elsewhere/app"}) {
		t.Fatalf("projects %v, %v", projects, err)
	}
	page, err := d.Sessions(ctx, "asx-studio", SessionsRequest{Project: "/elsewhere/app"})
	if err != nil || len(page.Sessions) != 1 || page.Sessions[0].Session.NativeID != "remote-a" {
		t.Fatalf("sessions %+v, %v", page, err)
	}
	if _, err := d.Sessions(ctx, "asx-studio", SessionsRequest{Project: "/work"}); err == nil {
		t.Fatal("a project selected only here was listed on the other machine")
	}
	detail, err := d.Session(ctx, "asx-studio", SessionKey{Agent: "codex", NativeID: "remote-a"})
	if err != nil || detail.Project != "/elsewhere/app" {
		t.Fatalf("detail %+v, %v", detail, err)
	}
	items, err := d.Items(ctx, "asx-studio", ItemRequest{Session: SessionKey{Agent: "codex", NativeID: "remote-a"}})
	if err != nil || len(items.Items) != 1 || len(items.Items[0].Attachments) != 1 || items.Items[0].Attachments[0].Openable {
		t.Fatalf("a file on another machine must not open here: %+v, %v", items, err)
	}
	if _, err := d.Session(ctx, "", SessionKey{Agent: "codex", NativeID: "remote-a"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the other machine's session leaked into this one: %v", err)
	}
}

func TestDesktopRefusesMachinesThatAreNotListed(t *testing.T) {
	d := machinesFixture(t, map[string]MachineReader{"asx-studio": remoteMachine(t, nil)}, nil)
	if _, err := d.Sessions(context.Background(), "asx-studio", SessionsRequest{Project: "/work"}); !errors.Is(err, remote.ErrUnknownMachine) {
		t.Fatalf("got %v, want ErrUnknownMachine", err)
	}
}

func TestDesktopAddsOnlyReachableMachinesAndProbesTheRest(t *testing.T) {
	d := machinesFixture(t, map[string]MachineReader{"asx-studio": remoteMachine(t, nil)}, nil)
	ctx := context.Background()
	if got, err := d.AddMachine(ctx, "asx-imac"); err != nil || got.Problem != ProblemNoAnswer || got.Machines != nil {
		t.Fatalf("adding an unreachable machine: %+v, %v", got, err)
	}
	if got, err := d.AddMachine(ctx, "bad name"); err != nil || got.Problem != ProblemInvalidName {
		t.Fatalf("adding a malformed name: %+v, %v", got, err)
	}
	list, err := d.AddMachine(ctx, "asx-studio")
	if err != nil || !slices.Equal(list.Machines, []string{"asx-studio"}) {
		t.Fatalf("list %v, %v", list, err)
	}
	if probe, err := d.ProbeMachine(ctx, "asx-studio"); err != nil || !probe.Online || probe.Sessions != 1 {
		t.Fatalf("probe %+v, %v", probe, err)
	}
	if list, err := d.RemoveMachine("asx-studio"); err != nil || len(list.Machines) != 0 {
		t.Fatalf("after removing %v, %v", list, err)
	}
	if _, err := d.ProbeMachine(ctx, "asx-studio"); !errors.Is(err, remote.ErrUnknownMachine) {
		t.Fatalf("probing a removed machine: %v", err)
	}
}

func TestDesktopDiscoversOnlyMachinesNotYetAdded(t *testing.T) {
	d := machinesFixture(t, map[string]MachineReader{"asx-studio": remoteMachine(t, nil)}, []string{"asx-imac", "asx-studio"})
	ctx := context.Background()
	if _, err := d.AddMachine(ctx, "asx-studio"); err != nil {
		t.Fatal(err)
	}
	found, err := d.DiscoverMachines(ctx)
	if err != nil || !slices.Equal(found, []string{"asx-imac"}) {
		t.Fatalf("found %v, %v", found, err)
	}
}

type silentMachine struct{ MachineReader }

func (silentMachine) Counts(context.Context) (store.Counts, error) {
	return store.Counts{}, remote.Unreachable{Host: "asx-imac", Reason: remote.NotServing}
}

func TestAddingAMachineThatDoesNotAnswerKeepsNoConnectionToIt(t *testing.T) {
	d := machinesFixture(t, map[string]MachineReader{"asx-imac": silentMachine{}}, nil)
	if got, err := d.AddMachine(context.Background(), "asx-imac"); err != nil || got.Problem != ProblemNotServing {
		t.Fatalf("adding a machine that is not serving: %+v, %v", got, err)
	}
	if len(d.machines.open) != 0 {
		t.Fatalf("kept connections to machines not on the list: %v", d.machines.open)
	}
}

func TestMachinesGiveThisMachineForTheEmptyNameAndRefuseItWhenItIsNotOpen(t *testing.T) {
	st := testkit.TempStore(t)
	local := Local(st, func() []string { return []string{"/work"} })
	r, err := NewMachines(t.TempDir(), local, nil).Reader("")
	if err != nil || r != local {
		t.Fatalf("this machine resolved to %v, %v", r, err)
	}
	if projects, err := r.Projects(context.Background()); err != nil || !slices.Equal(projects, []string{"/work"}) {
		t.Fatalf("projects %v, %v", projects, err)
	}
	if _, err := NewMachines(t.TempDir(), nil, nil).Reader(""); !errors.Is(err, ErrNoLocalMachine) {
		t.Fatalf("got %v, want ErrNoLocalMachine", err)
	}
}

type countingProjects struct {
	MachineReader
	calls int
}

func (c *countingProjects) Projects(ctx context.Context) ([]string, error) {
	c.calls++
	return c.MachineReader.Projects(ctx)
}

func TestDesktopAsksAnotherMachineForItsProjectsOnlyWhenTheyAreListed(t *testing.T) {
	counted := &countingProjects{MachineReader: remoteMachine(t, []string{"/elsewhere/app"})}
	d := machinesFixture(t, map[string]MachineReader{"asx-studio": counted}, nil)
	ctx := context.Background()
	if _, err := d.AddMachine(ctx, "asx-studio"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Projects(ctx, "asx-studio"); err != nil {
		t.Fatal(err)
	}
	key := SessionKey{Agent: "codex", NativeID: "remote-a"}
	for range 3 {
		if _, err := d.Session(ctx, "asx-studio", key); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Sessions(ctx, "asx-studio", SessionsRequest{Project: "/elsewhere/app"}); err != nil {
			t.Fatal(err)
		}
	}
	if counted.calls != 1 {
		t.Fatalf("asked for projects %d times, want once", counted.calls)
	}
	if _, err := d.Projects(ctx, "asx-studio"); err != nil || counted.calls != 2 {
		t.Fatalf("listing projects again did not refresh them: calls=%d, %v", counted.calls, err)
	}
	if _, err := d.RemoveMachine("asx-studio"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Session(ctx, "asx-studio", key); !errors.Is(err, remote.ErrUnknownMachine) {
		t.Fatalf("a removed machine still answered from the cache: %v", err)
	}
}
