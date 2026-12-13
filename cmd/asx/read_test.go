package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/service"
	"asx/internal/store"
	"asx/internal/testkit"
)

func textGolden(t *testing.T, name string, data []byte, cfg config.Config) {
	t.Helper()
	s := strings.ReplaceAll(string(data), cfg.Home, "/agent-home")
	s = strings.ReplaceAll(s, cfg.DataDir, "/data")
	path := filepath.Join("testdata", name+".golden.txt")
	if *update {
		put(t, path, []byte(s))
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if s != string(want) {
		t.Fatalf("text golden %s changed (use -update)", name)
	}
}
func TestReadFixtureContracts(t *testing.T) {
	cfg, core := captured(t)
	if err := core.Stop(); err != nil {
		t.Fatal(err)
	}
	d := depsFor(cfg)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"read-default", []string{"read", "claudecode/session-main"}},
		{"read-tools", []string{"read", "claudecode/session-main", "--tools"}},
		{"read-replies", []string{"read", "claudecode/session-main", "--replies", "all"}},
		{"read-full", []string{"read", "claudecode/session-main", "--turn", "1", "--full"}},
		{"read-multiple", []string{"read", "codex/session-old", "claudecode/session-main"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := successful(t, d, tc.args...)
			textGolden(t, tc.name, text, cfg)
			args := append(append([]string{}, tc.args...), "--json")
			wire := successful(t, d, args...)
			golden(t, tc.name, wire, cfg)
			if bytes.Contains(text, []byte("resume")) || bytes.Contains(wire, []byte(`"resume"`)) {
				t.Fatal("resume remains in read")
			}
			if again := successful(t, d, args...); !bytes.Equal(wire, again) {
				t.Fatal("unstable JSON")
			}
		})
	}
	var doc struct {
		Sessions []struct {
			readview.Header
			Turns []readview.Turn `json:"turns"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(successful(t, d, "read", "claudecode/session-main", "claudecode/session-main", "codex/session-old", "--json"), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Sessions) != 2 || len(doc.Sessions[0].Turns) != 4 {
		t.Fatal("duplicate references or turns")
	}
	for _, turn := range doc.Sessions[0].Turns {
		assistant := 0
		for _, item := range turn.Items {
			switch item.Kind {
			case "assistant_message":
				assistant++
			case "user_message":
			default:
				t.Fatal("unexpected default kind")
			}
		}
		if assistant > 1 {
			t.Fatal("intermediate replies")
		}
	}
}
func TestReadLatestHereAndUsage(t *testing.T) {
	cfg, core := captured(t)
	core.Stop()
	d := depsFor(cfg)
	d.cwd = "/workspace/example"
	var all struct {
		Sessions []sessionRow `json:"sessions"`
	}
	json.Unmarshal(successful(t, d, "list", "--json"), &all)
	for _, session := range all.Sessions {
		if session.Cwd != nil {
			d.cwd = *session.Cwd
			break
		}
	}
	var matching struct {
		Sessions []sessionRow `json:"sessions"`
	}
	json.Unmarshal(successful(t, d, "list", "--here", "--json"), &matching)
	if len(matching.Sessions) == 0 {
		t.Fatal("here did not match injected cwd")
	}
	var doc struct {
		Sessions []readview.Header `json:"sessions"`
	}
	json.Unmarshal(successful(t, d, "read", "latest", "--here", "--json"), &doc)
	if len(doc.Sessions) != 1 || doc.Sessions[0].SessionID != matching.Sessions[0].SessionID {
		t.Fatal("latest filter")
	}
	successful(t, d, "search", "prompt", "--here", "--json")
	d.cwd = "/not-a-project"
	code, _, _ := invoke(t, d, "read", "latest", "--here")
	if code != 1 {
		t.Fatal("empty latest")
	}
	d.cwdErr = errors.New("cwd unavailable")
	code, _, _ = invoke(t, d, "list", "--here")
	if code != 1 {
		t.Fatal("cwd error")
	}
	successful(t, d, "list", "--json")
	successful(t, d, "read", "--help")
	d.config = func() (config.Config, error) { t.Fatal("usage accessed config"); return config.Config{}, nil }
	for _, args := range [][]string{{"read"}, {"read", "bad-ref"}, {"read", "codex/"}, {"read", "codex/id", "--full"}, {"read", "codex/id", "--item-bytes", "0"}, {"read", "codex/id", "--session-bytes", "-1"}, {"read", "codex/id", "--turn", "-1"}, {"read", "codex/id", "--before", "-1"}, {"read", "codex/id", "--turn", "1", "--before", "2"}, {"read", "codex/id", "--replies", "bad"}, {"read", "codex/id", "--resume"}} {
		code, out, _ := invoke(t, d, args...)
		if code != 2 || len(out) != 0 {
			t.Fatalf("usage %v code=%d", args, code)
		}
	}
}
func TestReadUnknownAndReadOnly(t *testing.T) {
	cfg, core := captured(t)
	core.Stop()
	d := depsFor(cfg)
	before := directoryState(t, cfg.DataDir)
	for _, args := range [][]string{{"read", "codex/missing"}, {"read", "claudecode/session-main", "--turn", "999"}} {
		code, out, _ := invoke(t, d, args...)
		if code != 1 || len(out) != 0 {
			t.Fatal("missing reference output")
		}
	}
	successful(t, d, "read", "claudecode/session-main", "--json")
	after := directoryState(t, cfg.DataDir)
	if !equalState(before, after) {
		t.Fatal("read changed application files")
	}
	var out, stderr bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if run(ctx, []string{"read", "codex/session-old"}, &out, &stderr, d) != 1 || out.Len() != 0 {
		t.Fatal("cancellation")
	}
}
func equalState(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestReadSubagentAndErrorRedaction(t *testing.T) {
	cfg, core := captured(t)
	core.Stop()
	d := depsFor(cfg)
	successful(t, d, "read", "claudecode/session-main/agent-worker", "--json")
	ref := "codex/token=example-secret-value"
	code, _, stderr := invoke(t, d, "read", ref)
	if code != 1 || strings.Contains(stderr, "example-secret-value") || !strings.Contains(stderr, "[redacted:assignment]") {
		t.Fatal("error disclosed identifier")
	}
	code, _, stderr = invoke(t, d, "read", ref, "--raw")
	if code != 1 || !strings.Contains(stderr, "example-secret-value") {
		t.Fatal("raw error redacted")
	}
}

func TestReadUsageErrorsAreRedactedBeforeConfiguration(t *testing.T) {
	d := depsFor(config.Config{})
	d.config = func() (config.Config, error) { t.Fatal("usage error accessed config"); return config.Config{}, nil }
	cases := [][]string{
		{"read", "codex/example", "--token=example-secret-value"},
		{"read", "codex/example", "--item-bytes", "token=example-secret-value"},
		{"read", "codex/example", `--password="example-secret-value"`},
		{"read", "codex/example", `--password="fake\"example-secret-value"`},
		{"read", "codex/example", "--item-bytes", `password="example-secret-value"`},
		{"read", "codex/example", `--item-bytes=password="example-secret-value"`},
		{"read", "codex/example", "--raw", "--token=example-secret-value"},
		{"read", "codex/example", "--token=example-secret-value", "--raw"},
	}
	for _, args := range cases {
		code, out, stderr := invoke(t, d, args...)
		if code != 2 || len(out) != 0 || !strings.HasPrefix(stderr, "asx:") {
			t.Fatalf("usage: %v exit=%d", args, code)
		}
		if strings.Contains(stderr, "example-secret-value") || !strings.Contains(stderr, "[redacted:assignment]") {
			t.Errorf("usage value leaked: %v stderr=%s", args, stderr)
		}
	}
}

func TestReadLatestOffsets(t *testing.T) {
	cfg, core := captured(t)
	core.Stop()
	d := depsFor(cfg)
	var all struct {
		Sessions []sessionRow `json:"sessions"`
	}
	json.Unmarshal(successful(t, d, "list", "--subagents", "all", "--json"), &all)
	if len(all.Sessions) < 3 {
		t.Fatalf("fixture has %d sessions", len(all.Sessions))
	}
	var doc struct {
		Sessions []readview.Header `json:"sessions"`
	}
	json.Unmarshal(successful(t, d, "read", "latest~2", "latest", "latest~1", "latest~0", "--subagents", "all", "--json"), &doc)
	want := []string{all.Sessions[2].SessionID, all.Sessions[0].SessionID, all.Sessions[1].SessionID}
	if len(doc.Sessions) != len(want) {
		t.Fatalf("read %d sessions, want %d (latest and latest~0 are one session)", len(doc.Sessions), len(want))
	}
	for i, h := range doc.Sessions {
		if h.SessionID != want[i] {
			t.Fatalf("session %d = %s, want %s", i, h.SessionID, want[i])
		}
	}
	if code, out, _ := invoke(t, d, "read", fmt.Sprintf("latest~%d", len(all.Sessions)), "--subagents", "all"); code != 1 || len(out) != 0 {
		t.Fatalf("beyond the last session: code=%d", code)
	}
	for _, ref := range []string{"latest~", "latest~x", "latest~-1", "latest~01", "latest~1000"} {
		if code, out, _ := invoke(t, d, "read", ref); code != 2 || len(out) != 0 {
			t.Fatalf("%s: code=%d", ref, code)
		}
	}
}

func TestListHidesSubagentsByDefault(t *testing.T) {
	cfg, core := captured(t)
	core.Stop()
	d := depsFor(cfg)
	type page struct {
		Sessions []sessionRow `json:"sessions"`
	}
	main := decode[page](t, successful(t, d, "list", "--json")).Sessions
	all := decode[page](t, successful(t, d, "list", "--subagents", "all", "--json")).Sessions
	only := decode[page](t, successful(t, d, "list", "--subagents", "only", "--json")).Sessions
	if len(only) == 0 || len(main)+len(only) != len(all) {
		t.Fatalf("main=%d only=%d all=%d", len(main), len(only), len(all))
	}
	for _, s := range main {
		if s.ParentID != nil {
			t.Fatalf("default list shows subagent %s", s.SessionID)
		}
	}
}
func TestReadLatestSkipsSubagentsByDefault(t *testing.T) {
	cfg, core := captured(t)
	core.Stop()
	d := depsFor(cfg)
	main := decode[struct {
		Sessions []sessionRow `json:"sessions"`
	}](t, successful(t, d, "list", "--subagents", "exclude", "--json")).Sessions
	if len(main) != 2 {
		t.Fatalf("fixture has %d main sessions", len(main))
	}
	for i, s := range main {
		for _, command := range []string{"read", "export"} {
			out := decode[map[string]any](t, successful(t, d, command, fmt.Sprintf("latest~%d", i), "--json"))
			id := ""
			if command == "read" {
				id, _ = out["sessions"].([]any)[0].(map[string]any)["session_id"].(string)
			} else {
				id, _ = out["session"].(map[string]any)["session_id"].(string)
			}
			if id != s.SessionID {
				t.Fatalf("%s latest~%d = %s, want main session %s", command, i, id, s.SessionID)
			}
		}
	}
	if code, _, _ := invoke(t, d, "read", "latest~2"); code != 1 {
		t.Fatal("latest~N counted a subagent")
	}
	child := decode[struct {
		Sessions []readview.Header `json:"sessions"`
	}](t, successful(t, d, "read", "latest", "--subagents", "only", "--json")).Sessions
	if len(child) != 1 || !strings.Contains(child[0].SessionID, "/") {
		t.Fatalf("--subagents only did not reach the subagent: %+v", child)
	}
}

type latestAnchorReader struct {
	store.Store
	listCalls int
	limits    []int
	mutate    func() error
}

func (r *latestAnchorReader) ListSessions(ctx context.Context, q store.SessionQuery) (store.SessionPage, error) {
	page, err := r.Store.ListSessions(ctx, q)
	r.listCalls++
	r.limits = append(r.limits, q.Limit)
	if err == nil && r.listCalls == 1 && r.mutate != nil {
		err = r.mutate()
	}
	return page, err
}
func TestReadRelativeReferencesShareOneAnchor(t *testing.T) {
	for _, change := range []string{"append", "reorder"} {
		t.Run(change, func(t *testing.T) {
			s := testkit.TempStore(t)
			defer s.Close()
			ctx := context.Background()
			for i, id := range []string{"a", "b", "c"} {
				at := time.Unix(int64(30-i), 0)
				if err := s.Apply(ctx, store.SourceState{}, model.Batch{Sessions: []model.Session{{Key: model.SessionKey{Agent: "example", NativeID: id}, LastActiveAt: &at}}}); err != nil {
					t.Fatal(err)
				}
			}
			r := &latestAnchorReader{Store: s}
			r.mutate = func() error {
				id := "new"
				if change == "reorder" {
					id = "c"
				}
				at := time.Unix(40, 0)
				return s.Apply(ctx, store.SourceState{}, model.Batch{Sessions: []model.Session{{Key: model.SessionKey{Agent: "example", NativeID: id}, LastActiveAt: &at}}})
			}
			d := depsFor(config.Config{})
			d.open = func(config.Config) (*service.Sessions, func() error, error) {
				return service.NewSessions(r), func() error { return nil }, nil
			}
			got := decode[struct {
				Sessions []readview.Header `json:"sessions"`
			}](t, successful(t, d, "read", "latest", "latest~1", "latest~2", "latest~0", "example/b", "--json"))
			if len(got.Sessions) != 3 {
				t.Fatalf("shifted relative references: %+v", got)
			}
			for i, id := range []string{"a", "b", "c"} {
				if got.Sessions[i].SessionID != id {
					t.Errorf("session %d=%s, want %s", i, got.Sessions[i].SessionID, id)
				}
			}
			if r.listCalls != 1 || len(r.limits) != 1 || r.limits[0] != 3 {
				t.Fatalf("list calls=%d limits=%v", r.listCalls, r.limits)
			}
			r.listCalls = 0
			r.limits = nil
			successful(t, d, "read", "example/a", "--json")
			if r.listCalls != 0 {
				t.Fatal("explicit reference queried latest")
			}
		})
	}
}
