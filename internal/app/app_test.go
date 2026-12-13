package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"asx/internal/capture"
	"asx/internal/config"
	"asx/internal/fswatch"
	"asx/internal/provider/all"
	"asx/internal/store"
	"asx/internal/store/sqlite"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
	"github.com/klauspost/compress/zstd"
)

const timeout = 10 * time.Second

func eventually(t *testing.T, f func() bool) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if f() {
			return
		}
		select {
		case <-timer.C:
			t.Fatal("integration condition timed out")
		case <-ticker.C:
		}
	}
}
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../provider/codex/testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if name == "late" {
		data = bytes.Replace(data, []byte(`"id":"session-late"`), []byte(`"id":"session-late","cwd":"/workspace/demo"`), 1)
	}
	return data
}
func put(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func settings(t *testing.T) config.Config {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	return config.Config{Home: home, DataDir: dir, DBPath: filepath.Join(dir, "asx.db"), ReconcileInterval: time.Hour, Debounce: 10 * time.Millisecond, MaxParallelParse: 2, MaxBatchBytes: 1}
}
func source(cfg config.Config) string {
	return filepath.Join(cfg.Home, ".codex/sessions/2026/01/01/rollout-main.jsonl")
}
func start(t *testing.T, cfg config.Config) *Core {
	t.Helper()
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := c.Desktop.Projects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(snapshot.Projects))
	for _, project := range snapshot.Projects {
		paths = append(paths, project.Cwd)
	}
	if _, err := c.Desktop.SelectProjects(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	c.Start()
	t.Cleanup(func() {
		if err := c.Stop(); err != nil {
			t.Error(err)
		}
	})
	return c
}
func idle(t *testing.T, c *Core) {
	t.Helper()
	eventually(t, func() bool {
		s := c.Control.Status()
		return s.LastReconcile != nil && s.State == capture.StateIdle && s.PendingParses == 0
	})
}
func detail(c *Core, id string) (storetest.Content, error) {
	var d store.SessionDetail // names the key without importing model
	d.Session.Key.Agent, d.Session.Key.NativeID = "codex", id
	return storetest.ReadSession(context.Background(), c.store, d.Session.Key)
}
func ref(cfg config.Config) store.SourceState {
	var st store.SourceState
	st.Ref.Agent = "codex"
	st.Ref.Path = source(cfg)
	return st
}

func TestInitialCaptureAndParentLink(t *testing.T) {
	cfg := settings(t)
	put(t, source(cfg), fixture(t, "recent"))
	put(t, filepath.Join(filepath.Dir(source(cfg)), "rollout-child.jsonl"), fixture(t, "subagent"))
	c := start(t, cfg)
	idle(t, c)
	d, err := detail(c, "session-child")
	if err != nil || d.Session.ParentID == nil || *d.Session.ParentID != "session-main" {
		t.Fatalf("parent: %+v %v", d, err)
	}
}
func appendData(t *testing.T, path string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
func TestLiveAppendAndPartialLine(t *testing.T) {
	cfg := settings(t)
	data := fixture(t, "old")
	split := bytes.IndexByte(data, '\n') + 1
	put(t, source(cfg), data[:split])
	c := start(t, cfg)
	idle(t, c)
	appendData(t, source(cfg), data[split:len(data)-1])
	eventually(t, func() bool {
		d, err := detail(c, "session-old")
		return err == nil && len(d.Items) == 2
	})
	d, err := detail(c, "session-old")
	if err != nil {
		t.Fatal(err)
	}
	if d.Turns[0].End != "open" {
		t.Fatal("partial record parsed")
	}
	appendData(t, source(cfg), []byte{'\n'})
	eventually(t, func() bool {
		d, err := detail(c, "session-old")
		return err == nil && d.Turns[0].End == "completed"
	})
}
func TestRestartResumes(t *testing.T) {
	cfg := settings(t)
	data := fixture(t, "old")
	split := bytes.IndexByte(data, '\n') + 1
	put(t, source(cfg), data[:split])
	c := start(t, cfg)
	idle(t, c)
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	appendData(t, source(cfg), data[split:])
	c = start(t, cfg)
	idle(t, c)
	d, err := detail(c, "session-old")
	if err != nil || len(d.Items) != 2 || len(d.Usage) != 1 {
		t.Fatalf("restart: %+v %v", d, err)
	}
}
func TestRewriteDeletionAndDiagnosticDedup(t *testing.T) {
	cfg := settings(t)
	put(t, source(cfg), fixture(t, "recent"))
	c := start(t, cfg)
	idle(t, c)
	diags, err := c.Sessions.Diagnostics(context.Background(), 0)
	if err != nil || len(diags) != 1 {
		t.Fatal("diagnostic missing")
	}
	c.Stop()
	c = start(t, cfg)
	idle(t, c)
	diags, err = c.Sessions.Diagnostics(context.Background(), 0)
	if err != nil || len(diags) != 1 {
		t.Fatal("diagnostic duplicated")
	}
	put(t, source(cfg), fixture(t, "old"))
	c.Control.ReconcileNow()
	eventually(t, func() bool { _, err := detail(c, "session-old"); return err == nil })
	idle(t, c)
	if _, err = detail(c, "session-main"); err == nil {
		t.Fatal("old session survived rewrite")
	}
	if err = os.Remove(source(cfg)); err != nil {
		t.Fatal(err)
	}
	before := c.Control.Status().LastReconcile
	c.Control.ReconcileNow()
	eventually(t, func() bool { return c.Control.Status().LastReconcile.After(*before) })
	if _, err = detail(c, "session-old"); err != nil {
		t.Fatal("deleted source lost data")
	}
}
func TestPauseResumeAndStopReadOnly(t *testing.T) {
	cfg := settings(t)
	data := fixture(t, "old")
	split := bytes.IndexByte(data, '\n') + 1
	put(t, source(cfg), data[:split])
	c := start(t, cfg)
	idle(t, c)
	c.Control.Pause()
	eventually(t, func() bool { return c.Control.Status().State == capture.StatePaused })
	appendData(t, source(cfg), data[split:])
	c.Control.Resume()
	eventually(t, func() bool {
		d, err := detail(c, "session-old")
		return err == nil && len(d.Items) == 2
	})
	idle(t, c)
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	s, close, err := OpenReadOnly(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	var expected store.SessionDetail
	expected.Session.Key.Agent = "codex"
	expected.Session.Key.NativeID = "session-old"
	if _, err = s.Get(context.Background(), expected.Session.Key); err != nil {
		t.Fatal(err)
	}
}
func TestCompressionReplacement(t *testing.T) {
	cfg := settings(t)
	data := fixture(t, "old")
	put(t, source(cfg), data)
	c := start(t, cfg)
	idle(t, c)
	base := storetest.Dump(t, c.store)
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	put(t, source(cfg)+".zst", encoder.EncodeAll(data, nil))
	if err = os.Remove(source(cfg)); err != nil {
		t.Fatal(err)
	}
	c.Control.ReconcileNow()
	eventually(t, func() bool {
		_, ok, err := c.store.SourceState(context.Background(), compressedRef(cfg).Ref)
		return err == nil && ok
	})
	idle(t, c)
	if !reflect.DeepEqual(base, storetest.Dump(t, c.store)) {
		t.Fatal("compression changed captured data")
	}
}

// Child mode deliberately parks before its second transaction. SIGKILL never
// runs Core.Stop, so the restart exercises persisted, not in-memory, state.
func TestCrashRecovery(t *testing.T) {
	if raw := os.Getenv("ASX_CRASH_CHILD"); raw != "" {
		var cfg config.Config
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			t.Fatal(err)
		}
		c, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		wrapped := testkit.NewStore(c.store)
		wrapped.SetParkAfter(1)
		c.store = wrapped
		c.engine = capture.New(captureOptions(cfg), all.Providers(cfg.Home), wrapped, fswatch.New())
		c.Start()
		wrapped.Gate.AwaitArrival(t, timeout)
		fmt.Println("ready")
		select {}
	}
	cfg := settings(t)
	put(t, source(cfg), fixture(t, "old"))
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashRecovery$")
	cmd.Env = append(os.Environ(), "ASX_CRASH_CHILD="+string(raw))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	ready := make(chan bool, 1)
	go func() {
		s := bufio.NewScanner(stdout)
		for s.Scan() {
			if strings.TrimSpace(s.Text()) == "ready" {
				ready <- true
				return
			}
		}
		ready <- false
	}()
	if !testkit.Recv(t, ready, timeout) {
		t.Fatal("child did not become ready")
	}
	checkIncomplete := func() {
		s, err := sqlite.Open(cfg.DBPath, sqlite.ReadOnly)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		st, ok, err := s.SourceState(context.Background(), ref(cfg).Ref)
		if err != nil || !ok || len(st.Cursor) == 0 || st.Fingerprint.Size != 0 {
			t.Fatalf("not an interrupted capture: %+v %v %v", st, ok, err)
		}
	}
	checkIncomplete()
	if err = cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err = cmd.Wait(); err == nil {
		t.Fatal("child exited without SIGKILL")
	}
	checkIncomplete()
	c := start(t, cfg)
	idle(t, c)
	got := storetest.Dump(t, c.store)
	st, _, _ := c.store.SourceState(context.Background(), ref(cfg).Ref)
	clean := cfg
	clean.DataDir = t.TempDir()
	clean.DBPath = filepath.Join(clean.DataDir, "clean.db")
	other := start(t, clean)
	idle(t, other)
	want := storetest.Dump(t, other.store)
	cleanState, _, _ := other.store.SourceState(context.Background(), st.Ref)
	if !reflect.DeepEqual(got, want) || !bytes.Equal(st.Cursor, cleanState.Cursor) {
		t.Fatal("crash restart differs from clean capture")
	}
}
func TestStopWaitsForCommitAndInterruptedBackfill(t *testing.T) {
	cfg := settings(t)
	put(t, source(cfg), fixture(t, "old"))
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	wrapper := testkit.NewStore(c.store)
	wrapper.Gate.Close()
	c.store = wrapper
	c.engine = capture.New(captureOptions(cfg), all.Providers(cfg.Home), wrapper, fswatch.New())
	c.Start()
	t.Cleanup(func() { wrapper.Gate.Open(); c.Stop() })
	wrapper.Gate.AwaitArrival(t, timeout)
	stopped := make(chan error, 1)
	go func() { stopped <- c.Stop() }()
	select {
	case <-stopped:
		t.Fatal("stop returned before commit")
	default:
	}
	wrapper.Gate.Open()
	if err = testkit.Recv(t, stopped, timeout); err != nil {
		t.Fatal(err)
	}
	next := start(t, cfg)
	idle(t, next)
	d, err := detail(next, "session-old")
	if err != nil || len(d.Items) != 2 {
		t.Fatal("interrupted backfill did not resume")
	}
}

func compressedRef(cfg config.Config) store.SourceState {
	st := ref(cfg)
	st.Ref.Path += ".zst"
	return st
}

func TestInheritedMetadataDoesNotOverwriteParent(t *testing.T) {
	cfg := settings(t)
	parent := bytes.ReplaceAll(fixture(t, "old"), []byte("session-old"), []byte("inherited-parent"))
	put(t, source(cfg), parent)
	put(t, filepath.Join(filepath.Dir(source(cfg)), "rollout-child.jsonl"), fixture(t, "header"))
	c := start(t, cfg)
	idle(t, c)
	d, err := detail(c, "inherited-parent")
	if err != nil || d.Session.Cwd == nil || *d.Session.Cwd != "/workspace/demo" || len(d.Items) != 2 {
		t.Fatalf("parent overwritten by child header: %+v %v", d, err)
	}
	batched := storetest.Dump(t, c.store)
	c.Stop()
	c = start(t, cfg)
	idle(t, c)
	if !reflect.DeepEqual(batched, storetest.Dump(t, c.store)) {
		t.Fatal("restart changed header identity")
	}
	clean := cfg
	clean.DataDir = t.TempDir()
	clean.DBPath = filepath.Join(clean.DataDir, "clean.db")
	clean.MaxBatchBytes = 0
	other := start(t, clean)
	idle(t, other)
	if !reflect.DeepEqual(batched, storetest.Dump(t, other.store)) {
		t.Fatal("batch size changed sessions")
	}
}

func TestSecondWriterOnSameDataDirIsRefused(t *testing.T) {
	cfg := settings(t)
	first, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(cfg); !errors.Is(err, ErrInUse) {
		t.Fatalf("second New = %v, want ErrInUse", err)
	}
	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}
	again, err := New(cfg)
	if err != nil {
		t.Fatalf("New after Stop = %v", err)
	}
	again.Stop()
}

func TestLateTurnEventsAcrossRestart(t *testing.T) {
	cfg := settings(t)
	lines := bytes.SplitAfter(fixture(t, "late"), []byte("\n"))
	// The first six records end with two pending calls in turn-a.
	put(t, source(cfg), bytes.Join(lines[:6], nil))
	c := start(t, cfg)
	idle(t, c)
	var expected store.SessionDetail
	expected.Session.Key.Agent = "codex"
	expected.Session.Key.NativeID = "session-late"
	before, err := storetest.ReadSession(context.Background(), c.store, expected.Session.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.ToolCalls) != 2 || before.ToolCalls[0].ResultItemSeq != nil || before.ToolCalls[1].ResultItemSeq != nil {
		t.Fatal("fixture did not stop with pending calls")
	}
	if err = c.Stop(); err != nil {
		t.Fatal(err)
	}
	appendData(t, source(cfg), bytes.Join(lines[6:], nil))
	c = start(t, cfg)
	idle(t, c)
	after, err := storetest.ReadSession(context.Background(), c.store, before.Session.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Items) != 8 || len(after.ToolCalls) != 2 || len(after.Turns) != 2 || string(after.Turns[0].End) != "completed" || string(after.Turns[1].End) != "completed" {
		t.Fatalf("late events after restart: %+v", after)
	}
	for _, call := range after.ToolCalls {
		if call.TurnSeq != 0 || call.ResultItemSeq == nil {
			t.Fatalf("pending call not completed: %+v", call)
		}
	}
	rows, err := c.Sessions.Stats(context.Background(), store.StatsQuery{GroupBy: store.GroupModel})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Key != "model-a-final" || rows[0].OutputTokens != 3 || rows[1].Key != "model-b" || rows[1].OutputTokens != 5 {
		t.Fatalf("late usage attributed incorrectly: %+v", rows)
	}
}

// Both agents pass through the same scheduler and SQLite transaction boundary.
// Restart after a pending Claude call, then finish the split response, tools
// and child session while retaining the already captured Codex session.
func TestClaudeCaptureAcrossRestart(t *testing.T) {
	cfg := settings(t)
	put(t, source(cfg), fixture(t, "old"))
	data, err := os.ReadFile("../provider/claudecode/testdata/main.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(data, []byte{'\n'})
	path := filepath.Join(cfg.Home, ".claude/projects/example/session-main.jsonl")
	put(t, path, bytes.Join(lines[:4], nil))
	c := start(t, cfg)
	idle(t, c)
	var d store.SessionDetail
	d.Session.Key.Agent = "claudecode"
	d.Session.Key.NativeID = "session-main"
	first, err := storetest.ReadSession(context.Background(), c.store, d.Session.Key)
	if err != nil || len(first.ToolCalls) != 1 || first.ToolCalls[0].ResultItemSeq != nil {
		t.Fatalf("pending %+v %v", first, err)
	}
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	appendData(t, path, bytes.Join(lines[4:], nil))
	child, err := os.ReadFile("../provider/claudecode/testdata/child.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(filepath.Dir(path), "session-main/subagents/agent-worker.jsonl"), child)
	c = start(t, cfg)
	idle(t, c)
	got, err := storetest.ReadSession(context.Background(), c.store, d.Session.Key)
	if err != nil || len(got.Items) != 16 || len(got.Usage) != 4 || len(got.ToolCalls) != 3 || len(got.Turns) != 4 {
		t.Fatalf("restart %+v %v", got, err)
	}
	for _, call := range got.ToolCalls {
		if *call.NativeID == "call-pending" {
			if call.ResultItemSeq != nil || call.OK != nil {
				t.Fatal("pending call completed")
			}
			continue
		}
		want := 6
		ok := true
		if *call.NativeID == "call-y" {
			want = 5
			ok = false
		}
		if call.ResultItemSeq == nil || *call.ResultItemSeq != want || call.OK == nil || *call.OK != ok {
			t.Fatalf("result %+v", call)
		}
	}
	var output int64
	for _, u := range got.Usage {
		if u.OutputTokens != nil {
			output += *u.OutputTokens
		}
	}
	if output != 24 {
		t.Fatalf("output %d", output)
	}
	if got.Title == nil || *got.Title != "Claude final name" {
		t.Fatal("title missing")
	}
	d.Session.Key.NativeID = "session-main/agent-worker"
	sub, err := storetest.ReadSession(context.Background(), c.store, d.Session.Key)
	if err != nil || sub.Session.ParentID == nil || *sub.Session.ParentID != "session-main" || len(sub.Items) != 2 {
		t.Fatalf("child %+v %v", sub, err)
	}
	if codex, err := detail(c, "session-old"); err != nil || len(codex.Items) != 2 {
		t.Fatalf("Codex %+v %v", codex, err)
	}
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	c = start(t, cfg)
	idle(t, c)
	d.Session.Key.NativeID = "session-main"
	again, err := storetest.ReadSession(context.Background(), c.store, d.Session.Key)
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatalf("unchanged restart differs: %v", err)
	}
}

func TestQueuedInputAppendAndRestart(t *testing.T) {
	cfg := settings(t)
	data, err := os.ReadFile("../provider/claudecode/testdata/queued.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(data, []byte{'\n'})
	path := filepath.Join(cfg.Home, ".claude/projects/example/session-queued.jsonl")
	initial := bytes.Join(lines[:2], nil)
	put(t, path, initial)
	c := start(t, cfg)
	idle(t, c)
	var key store.SessionDetail
	key.Session.Key.Agent = "claudecode"
	key.Session.Key.NativeID = "session-queued"
	read := func() (storetest.Content, error) {
		return storetest.ReadSession(context.Background(), c.store, key.Session.Key)
	}
	half := len(lines[2]) / 2
	appendData(t, path, lines[2][:half])
	eventually(t, func() bool {
		sources, err := c.store.ListSources(context.Background())
		if err != nil {
			return false
		}
		for _, s := range sources {
			if s.Ref.Path == path && s.Fingerprint.Size == int64(len(initial)+half) {
				return true
			}
		}
		return false
	})
	partial, err := read()
	if err != nil || len(partial.Turns) != 1 || len(partial.Items) != 2 {
		t.Fatalf("partial queue opened a turn: %+v %v", partial, err)
	}
	appendData(t, path, lines[2][half:])
	eventually(t, func() bool { d, err := read(); return err == nil && len(d.Turns) == 2 && len(d.Items) == 3 })
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	appendData(t, path, bytes.Join(lines[3:], nil))
	c = start(t, cfg)
	idle(t, c)
	got, err := read()
	if err != nil || len(got.Turns) != 7 || len(got.Items) != 16 || len(got.Usage) != 7 || len(got.ToolCalls) != 1 {
		t.Fatalf("queued restart: %+v %v", got, err)
	}
	var total int64
	for _, u := range got.Usage {
		expected := map[string]int{"m0": 0, "m1": 1, "m2": 2, "m3": 3, "m4": 4, "m5": 5, "m6": 6}[u.Key]
		if u.TurnSeq != expected {
			t.Fatalf("response %s in turn %d want %d", u.Key, u.TurnSeq, expected)
		}
		total += *u.OutputTokens
	}
	if total != 40 {
		t.Fatalf("output %d", total)
	}
	call := got.ToolCalls[0]
	if call.TurnSeq != 0 || call.ResultItemSeq == nil || *call.ResultItemSeq != 3 || call.OK == nil || !*call.OK {
		t.Fatalf("result %+v", call)
	}
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	c = start(t, cfg)
	idle(t, c)
	again, err := read()
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatalf("second restart differs: %v", err)
	}
}

func TestClaudeReviewRegressionsAcrossRestart(t *testing.T) {
	cases := []struct {
		name                              string
		split, initialTurns, turns, items int
	}{
		{"ancestry", 3, 1, 2, 5},
		{"late-interruption", 2, 2, 2, 4},
		{"input-images", 2, 1, 6, 6},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := settings(t)
			data, err := os.ReadFile("../provider/claudecode/testdata/" + tc.name + ".jsonl")
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.SplitAfter(data, []byte{'\n'})
			path := filepath.Join(cfg.Home, ".claude/projects/example/session-"+tc.name+".jsonl")
			put(t, path, bytes.Join(lines[:tc.split], nil))
			c := start(t, cfg)
			idle(t, c)
			var key store.SessionDetail
			key.Session.Key.Agent = "claudecode"
			key.Session.Key.NativeID = "session-" + tc.name
			read := func() (storetest.Content, error) {
				return storetest.ReadSession(context.Background(), c.store, key.Session.Key)
			}
			first, err := read()
			if err != nil || len(first.Turns) != tc.initialTurns {
				t.Fatalf("initial %+v %v", first, err)
			}
			if tc.name == "late-interruption" && first.Turns[0].End != "unknown" {
				t.Fatal("restart must begin with an unresolved old turn")
			}
			if err := c.Stop(); err != nil {
				t.Fatal(err)
			}
			appendData(t, path, bytes.Join(lines[tc.split:], nil))
			c = start(t, cfg)
			idle(t, c)
			got, err := read()
			if err != nil || len(got.Turns) != tc.turns || len(got.Items) != tc.items {
				t.Fatalf("restart %+v %v", got, err)
			}
			switch tc.name {
			case "ancestry":
				expected := map[string]int{"response-a-1": 0, "response-a-2": 0, "response-b": 1}
				if len(got.Usage) != len(expected) {
					t.Fatal("missing usage")
				}
				for _, u := range got.Usage {
					seq, ok := expected[u.Key]
					if !ok || u.TurnSeq != seq {
						t.Fatalf("ancestry lost: %+v", u)
					}
				}
			case "late-interruption":
				if got.Turns[0].End != "interrupted" || got.Turns[0].EndedAt == nil || got.Turns[0].EndedAt.Second() != 2 || got.Turns[1].End != "open" {
					t.Fatalf("ends %+v", got.Turns)
				}
				if len(got.Usage) != 2 || got.Usage[0].TurnSeq != 0 || got.Usage[1].TurnSeq != 1 {
					t.Fatalf("interruption changed current input %+v", got.Usage)
				}
			case "input-images":
				var texts []string
				for _, item := range got.Items {
					if item.Kind != "user_message" || item.Text == nil {
						t.Fatal("unexpected image item")
					}
					texts = append(texts, *item.Text)
				}
				if strings.Join(texts, "|") != "A|[image]|[image]|Describe this\n[image]|Actual request\n[image]|[image]" {
					t.Fatalf("prompts %+v", texts)
				}
			}
			if err := c.Stop(); err != nil {
				t.Fatal(err)
			}
			c = start(t, cfg)
			idle(t, c)
			again, err := read()
			if err != nil || !reflect.DeepEqual(got, again) {
				t.Fatalf("unchanged restart differs: %v", err)
			}
		})
	}
}

func TestDetectWithoutDatabaseOrCapture(t *testing.T) {
	cfg := settings(t)
	put(t, filepath.Join(cfg.Home, ".claude/projects/example/session-main.jsonl"), []byte(`{"type":"user","version":"2.1.0"}`+"\n"))
	rows, err := Detect(context.Background(), cfg)
	if err != nil || len(rows) != 2 {
		t.Fatalf("detection %+v %v", rows, err)
	}
	found := false
	for _, r := range rows {
		if r.Agent == "claudecode" {
			found = r.Installed && r.Version != nil && *r.Version == "2.1.0" && r.Capabilities.Tokens
		}
	}
	if !found {
		t.Fatal("Claude detection missing")
	}
	files, err := os.ReadDir(cfg.DataDir)
	if err != nil || len(files) != 0 {
		t.Fatal("detection created database or lock")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Detect(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatal("detection ignored cancellation")
	}
}

func TestDetectReportsOneProviderFailure(t *testing.T) {
	cfg := settings(t)
	put(t, filepath.Join(cfg.Home, ".claude/projects/example/session-main/subagents"), []byte("not a directory"))
	rows, err := Detect(context.Background(), cfg)
	if err != nil || len(rows) != 2 {
		t.Fatalf("detection stopped %+v %v", rows, err)
	}
	for _, r := range rows {
		if r.Agent == "claudecode" && r.Error != nil {
			return
		}
	}
	t.Fatal("missing per-agent finding")
}
