package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"asx/internal/app"
	"asx/internal/config"
	"asx/internal/export"
	"asx/internal/memstore"
	"asx/internal/model"
	"asx/internal/service"
	"asx/internal/store"
)

var update = flag.Bool("update", false, "rewrite CLI golden files")

func put(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T, agent, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../internal/provider/" + agent + "/testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func settings(t *testing.T) config.Config {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	return config.Config{Home: home, DataDir: dir, DBPath: filepath.Join(dir, "asx.db"), ReconcileInterval: time.Hour, Debounce: time.Millisecond, MaxParallelParse: 2, MaxBatchBytes: 4 << 20}
}
func awaitIdle(t *testing.T, c *app.Core) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s := c.Control.Status()
		if s.State == "error" {
			t.Fatal("capture failed")
		}
		if s.LastReconcile != nil && s.State == "idle" && s.PendingParses == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("capture did not drain")
}
func captured(t *testing.T) (config.Config, *app.Core) {
	t.Helper()
	cfg := settings(t)
	old := strings.ReplaceAll(string(fixture(t, "codex", "old")), "Old prompt", `\u89e3\u6790 Old prompt`)
	put(t, filepath.Join(cfg.Home, ".codex/sessions/2026/01/01/rollout-main.jsonl"), []byte(old))
	put(t, filepath.Join(cfg.Home, ".claude/projects/example/session-main.jsonl"), fixture(t, "claudecode", "main"))
	put(t, filepath.Join(cfg.Home, ".claude/projects/example/session-main/subagents/agent-worker.jsonl"), fixture(t, "claudecode", "child"))
	core, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Desktop.Projects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(snapshot.Projects))
	for _, project := range snapshot.Projects {
		paths = append(paths, project.Cwd)
	}
	if _, err := core.Desktop.SelectProjects(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	core.Start()
	t.Cleanup(func() { core.Stop() })
	awaitIdle(t, core)
	return cfg, core
}
func depsFor(cfg config.Config) dependencies {
	d := defaults()
	d.config = func() (config.Config, error) { return cfg, nil }
	d.location = time.FixedZone("TEST", 8*60*60)
	return d
}
func invoke(t *testing.T, d dependencies, args ...string) (int, []byte, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := run(context.Background(), args, &out, &stderr, d)
	return code, out.Bytes(), stderr.String()
}
func successful(t *testing.T, d dependencies, args ...string) []byte {
	t.Helper()
	code, out, stderr := invoke(t, d, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("%v: exit=%d stderr=%s", args, code, stderr)
	}
	return out
}
func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("JSON: %v\n%s", err, data)
	}
	return v
}
func asciiJSON(data []byte) []byte {
	var b strings.Builder
	for _, r := range string(data) {
		if r <= 127 {
			b.WriteRune(r)
		} else if r <= 0xffff {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			a, z := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, a, z)
		}
	}
	return []byte(b.String())
}
func golden(t *testing.T, name string, data []byte, cfg config.Config) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var v any
	if err := decoder.Decode(&v); err != nil {
		t.Fatal(err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatal("not exactly one JSON document")
	}
	var normalize func(any) any
	normalize = func(value any) any {
		switch x := value.(type) {
		case string:
			x = strings.ReplaceAll(x, cfg.Home, "/agent-home")
			return strings.ReplaceAll(x, cfg.DataDir, "/data")
		case map[string]any:
			for k, val := range x {
				if k == "database_bytes" {
					x[k] = json.Number("123456")
				} else {
					x[k] = normalize(val)
				}
			}
		case []any:
			for i := range x {
				x[i] = normalize(x[i])
			}
		}
		return value
	}
	v = normalize(v)
	formatted, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	formatted = append(asciiJSON(formatted), '\n')
	path := filepath.Join("testdata", name+".golden.json")
	if *update {
		put(t, path, formatted)
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s: %v (use -update)", name, err)
	}
	if !bytes.Equal(formatted, want) {
		t.Fatalf("golden %s changed (use -update)\ngot %s", name, formatted)
	}
}
func TestCommandJSONContracts(t *testing.T) {
	cfg, core := captured(t)
	if err := core.Stop(); err != nil {
		t.Fatal(err)
	}
	d := depsFor(cfg)
	cases := []struct {
		name string
		args []string
	}{
		{"list", []string{"list", "--json"}},
		{"search", []string{"search", "prompt", "--json"}},
		{"search-empty", []string{"search", "!!!", "--json"}},
		{"show", []string{"show", "claudecode", "session-main", "--json", "--limit", "2"}},
		{"stats", []string{"stats", "--by", "model", "--json"}},
		{"export", []string{"export", "claudecode", "session-main", "--json"}},
		{"status", []string{"status", "--json"}},
		{"doctor", []string{"doctor", "--json"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { golden(t, tc.name, successful(t, d, tc.args...), cfg) })
	}
	var listing struct {
		Sessions []sessionRow `json:"sessions"`
	}
	listing = decode[struct {
		Sessions []sessionRow `json:"sessions"`
	}](t, successful(t, d, "list", "--json"))
	if len(listing.Sessions) != 3 {
		t.Fatalf("session count %d", len(listing.Sessions))
	}
	var shown struct {
		showHeader
		Items []export.Entry `json:"items"`
	}
	shown = decode[struct {
		showHeader
		Items []export.Entry `json:"items"`
	}](t, successful(t, d, "show", "claudecode", "session-main", "--json", "--limit", "1"))
	if len(shown.Turns) != 4 || len(shown.Items) != 16 {
		t.Fatal("show lost turns or pages")
	}
	// From main.jsonl: input is recorded for turns 0 and 1 (30 tokens), output
	// for turns 0, 1 and 3 (24 tokens), turn 2 has no usage, cost for none.
	tot := shown.Totals
	if tot.Input.Known == nil || *tot.Input.Known != 30 || tot.Input.UnknownTurns != 2 ||
		tot.Output.Known == nil || *tot.Output.Known != 24 || tot.Output.UnknownTurns != 1 ||
		tot.Cost.Known != nil || tot.Cost.UnknownTurns != 4 {
		t.Fatalf("show totals hide turns without usage: %+v", tot)
	}
	states := map[string]bool{}
	for _, item := range shown.Items {
		if c := item.ToolCall; c != nil {
			states[toolState(c.OK)] = true
		}
		if item.Kind == "reasoning" && (item.Text != nil || !item.Collapsed) {
			t.Fatal("reasoning leaked")
		}
	}
	if !states["OK"] || !states["failed"] || !states["pending"] {
		t.Fatalf("states %v", states)
	}
	text := string(successful(t, d, "show", "claudecode", "session-main"))
	if strings.Contains(text, "Check ordering") {
		t.Fatal("default reasoning not collapsed")
	}
	if full := string(successful(t, d, "show", "claudecode", "session-main", "--full")); !strings.Contains(full, "Check ordering") {
		t.Fatal("full reasoning missing")
	}
	scoped := decode[struct {
		Turns []export.Turn  `json:"turns"`
		Items []export.Entry `json:"items"`
	}](t, successful(t, d, "show", "claudecode", "session-main", "--turn", "1", "--json", "--limit", "1"))
	if len(scoped.Turns) != 1 || scoped.Turns[0].Seq != 1 {
		t.Fatal("turn selection ignored")
	}
	for _, item := range scoped.Items {
		if item.TurnSeq != 1 {
			t.Fatal("turn selection spilled")
		}
	}
	var grouped struct {
		Groups []statsRow `json:"groups"`
	}
	grouped = decode[struct {
		Groups []statsRow `json:"groups"`
	}](t, successful(t, d, "stats", "--by", "model", "--json"))
	unknown := false
	for _, g := range grouped.Groups {
		if g.Key == nil {
			unknown = true
		}
		if g.UnknownCost != g.Turns {
			t.Fatal("cost missingness lost")
		}
		// No price is known for any turn, so the subtotal is unknown, not 0.
		if g.KnownCost != nil {
			t.Fatalf("cost subtotal %v with every turn unknown", *g.KnownCost)
		}
	}
	if text := string(successful(t, d, "stats", "--by", "model")); !strings.Contains(text, "known_cost_usd=unknown") || strings.Contains(text, "known_cost_usd=0") {
		t.Fatalf("cost shown as a number:\n%s", text)
	}
	if !unknown || !strings.Contains(string(successful(t, d, "stats", "--by", "model")), "unknown") {
		t.Fatal("unknown model group lost")
	}
	sessions, closeFn, err := app.OpenReadOnly(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	for _, format := range []export.Format{export.JSON, export.Markdown} {
		var want bytes.Buffer
		if err := sessions.Export(context.Background(), &want, model.SessionKey{Agent: "claudecode", NativeID: "session-main"}, format); err != nil {
			t.Fatal(err)
		}
		got := successful(t, d, "export", "claudecode", "session-main", "--format", string(format))
		if !bytes.Equal(want.Bytes(), got) {
			t.Fatal("CLI export diverged from package")
		}
	}
	query := string([]rune{0x89e3, 0x6790})
	if hits := decode[struct {
		Hits []hitRow `json:"hits"`
	}](t, successful(t, d, "search", query, "--json")); len(hits.Hits) != 1 || !strings.Contains(hits.Hits[0].Snippet, query) {
		t.Fatalf("two-character search %+v", hits)
	}
}
func TestPagingFiltersAndTextGroups(t *testing.T) {
	cfg, core := captured(t)
	core.Stop()
	d := depsFor(cfg)
	seen := map[string]bool{}
	cursor := ""
	for {
		args := []string{"search", "prompt", "--json", "--limit", "1"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		p := decode[struct {
			Hits []hitRow `json:"hits"`
			Next *string  `json:"next"`
		}](t, successful(t, d, args...))
		for _, h := range p.Hits {
			k := fmt.Sprintf("%s/%s/%v/%v", h.Agent, h.SessionID, display(h.TurnSeq), display(h.ItemSeq))
			if seen[k] {
				t.Fatal("duplicate search hit")
			}
			seen[k] = true
		}
		if p.Next == nil {
			break
		}
		cursor = *p.Next
	}
	if len(seen) < 4 {
		t.Fatal("missing paged hits")
	}
	text := string(successful(t, d, "search", "prompt"))
	if strings.Count(text, "claudecode/session-main\n") != 1 {
		t.Fatal("hits were not grouped")
	}
	first := decode[struct {
		Sessions []sessionRow `json:"sessions"`
		Next     *string      `json:"next"`
	}](t, successful(t, d, "list", "--limit", "1", "--json"))
	if first.Next == nil || len(first.Sessions) != 1 {
		t.Fatal("list not paged")
	}
	second := decode[struct {
		Sessions []sessionRow `json:"sessions"`
	}](t, successful(t, d, "list", "--limit", "1", "--cursor", *first.Next, "--json"))
	if len(second.Sessions) != 1 || second.Sessions[0].SessionID == first.Sessions[0].SessionID {
		t.Fatal("list repeated")
	}
	nextText := string(successful(t, d, "list", "--limit", "1"))
	if !strings.Contains(nextText, "next: asx 'list' '--cursor'") {
		t.Fatal("missing continuation command")
	}
	filtered := decode[struct {
		Sessions []sessionRow `json:"sessions"`
	}](t, successful(t, d, "list", "--agent", "claudecode", "--subagents", "only", "--json"))
	if len(filtered.Sessions) != 1 || filtered.Sessions[0].ParentID == nil {
		t.Fatal("filters ignored")
	}
	if empty := successful(t, d, "search", "!!!"); len(empty) != 0 {
		t.Fatal("empty text query produced output")
	}
	if line := string(successful(t, d, "list", "--agent", "codex")); !strings.Contains(line, "08:00:06 TEST") {
		t.Fatalf("local display zone ignored: %s", line)
	}
}
func TestUsageErrorsBeforeDatabaseAccess(t *testing.T) {
	d := defaults()
	d.config = func() (config.Config, error) { t.Fatal("usage accessed configuration"); return config.Config{}, nil }
	for _, args := range [][]string{nil, {"unknown"}, {"show", "codex"}, {"show", "codex", "x", "--turn", "-1"}, {"list", "--nope"}, {"search", "x", "--fields", "bad"}, {"search", "x", "--sort", "bad"}, {"stats", "--by", "bad"}, {"list", "--since", "bad"}, {"list", "--since", "2026-02-01", "--until", "2026-01-01"}, {"export", "codex", "x", "--format", "bad"}, {"export", "codex", "x", "--format", "markdown", "--json"}} {
		code, out, stderr := invoke(t, d, args...)
		if code != 2 || len(out) != 0 || !strings.HasPrefix(stderr, "asx:") {
			t.Fatalf("usage %v: %d %s %s", args, code, out, stderr)
		}
	}
	for _, args := range [][]string{{"--help"}, {"show", "--help"}} {
		code, _, stderr := invoke(t, d, args...)
		if code != 0 || stderr != "" {
			t.Fatal("help needs database")
		}
	}
}
func directoryState(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() || strings.HasSuffix(path, "-wal") || strings.HasSuffix(path, "-shm") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		out[rel] = fmt.Sprintf("%x/%d/%d", sha256.Sum256(data), info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestReadOnlyMissingDatabaseAndRuntimeErrors(t *testing.T) {
	cfg := settings(t)
	d := depsFor(cfg)
	before := directoryState(t, cfg.DataDir)
	for _, args := range [][]string{{"list"}, {"search", "prompt"}, {"show", "codex", "missing"}, {"stats"}, {"export", "codex", "missing"}, {"status"}} {
		code, out, stderr := invoke(t, d, args...)
		if code != 1 || len(out) != 0 || !strings.Contains(stderr, "start the app") {
			t.Fatalf("missing DB %d %s", code, stderr)
		}
	}
	report := decode[doctorView](t, successful(t, d, "doctor", "--json"))
	if report.Database.Readable || report.Database.Error == nil || len(report.Agents) != 2 {
		t.Fatal("doctor stopped on missing database")
	}
	if !reflect.DeepEqual(before, directoryState(t, cfg.DataDir)) {
		t.Fatal("missing DB created files")
	}
	cfg, core := captured(t)
	core.Stop()
	d = depsFor(cfg)
	before = directoryState(t, cfg.DataDir)
	for _, args := range [][]string{{"show", "codex", "missing"}, {"show", "claudecode", "session-main", "--turn", "999"}, {"search", "prompt", "--cursor", "bad"}, {"list", "--cursor", "bad"}} {
		code, out, _ := invoke(t, d, args...)
		if code != 1 || len(out) != 0 {
			t.Fatalf("runtime %v exit=%d stdout=%s", args, code, out)
		}
	}
	for _, args := range [][]string{{"list"}, {"search", "prompt"}, {"show", "claudecode", "session-main"}, {"stats"}, {"export", "codex", "session-old"}, {"status"}, {"doctor"}} {
		successful(t, d, args...)
	}
	if !reflect.DeepEqual(before, directoryState(t, cfg.DataDir)) {
		t.Fatal("CLI changed database or application files")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestOutputFailureAndCancellation(t *testing.T) {
	cfg, core := captured(t)
	core.Stop()
	d := depsFor(cfg)
	for _, args := range [][]string{{"list", "--json"}, {"show", "claudecode", "session-main", "--full"}, {"export", "codex", "session-old"}, {"doctor"}, {"show", "--help"}} {
		var stderr bytes.Buffer
		code := run(context.Background(), args, failingWriter{}, &stderr, d)
		if code != 1 || !strings.Contains(stderr.String(), "closed pipe") {
			t.Fatalf("writer error %v code=%d %s", args, code, stderr.String())
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, stderr bytes.Buffer
	if code := run(ctx, []string{"list"}, &out, &stderr, d); code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "canceled") {
		t.Fatal("ignored cancellation")
	}
}
func TestShowStreamsLargeSession(t *testing.T) {
	s := memstore.New()
	defer s.Close()
	key := model.SessionKey{Agent: "example", NativeID: "large"}
	b := model.Batch{Sessions: []model.Session{{Key: key}}, Turns: []model.Turn{{Session: key, End: model.TurnCompleted}}}
	for i := 0; i < store.MaxPageSize+3; i++ {
		text := fmt.Sprintf("message-%04d", i)
		b.Items = append(b.Items, model.Item{Session: key, Seq: i, Text: &text, Kind: model.ItemAssistantMessage})
	}
	if err := s.Apply(context.Background(), store.SourceState{Ref: model.SourceRef{Agent: "example", Path: "/fixture.jsonl"}}, b); err != nil {
		t.Fatal(err)
	}
	d := depsFor(config.Config{})
	d.open = func(config.Config) (*service.Sessions, func() error, error) {
		return service.NewSessions(s), func() error { return nil }, nil
	}
	got := decode[struct {
		Items []export.Entry `json:"items"`
	}](t, successful(t, d, "show", "example", "large", "--json", "--limit", "7"))
	if len(got.Items) != store.MaxPageSize+3 {
		t.Fatal("show stopped at first page")
	}
	for i, item := range got.Items {
		if item.Seq != i || item.Text == nil || *item.Text != fmt.Sprintf("message-%04d", i) {
			t.Fatal("show reordered items")
		}
	}
}
func TestFilterDateAndFlagOrder(t *testing.T) {
	loc := time.FixedZone("TEST", 8*60*60)
	o, _, err := parseOptions("search", []string{"needle", "--agent", "codex", "--agent", "claudecode", "--model", "a", "--model", "b", "--repo", "example.com/team/project", "--branch", "main", "--since", "2026-01-01", "--until", "2026-01-02T00:00:00Z", "--limit", "99999"}, loc)
	if err != nil || len(o.filter.Agents) != 2 || len(o.filter.Models) != 2 || o.limit != store.MaxPageSize || o.filter.Since == nil || o.filter.Since.UTC().Hour() != 16 || o.filter.Until.UTC().Hour() != 0 {
		t.Fatalf("filters %+v %v", o, err)
	}
	literal, _, err := parseOptions("search", []string{"--", "--json"}, loc)
	if err != nil || literal.json || literal.args[0] != "--json" {
		t.Fatal("-- not respected")
	}
}

func TestReadsCommittedWALWithoutTakingWriteLock(t *testing.T) {
	cfg, core := captured(t)
	d := depsFor(cfg)
	successful(t, d, "list", "--json")
	// A new title source creates a real capture commit while the writer stays open.
	put(t, filepath.Join(cfg.Home, ".codex/session_index.jsonl"), []byte(`{"id":"session-old","thread_name":"Live title","updated_at":"2026-01-02T00:00:00Z"}`+"\n"))
	core.Control.ReconcileNow()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		page := decode[struct {
			Sessions []sessionRow `json:"sessions"`
		}](t, successful(t, d, "list", "--agent", "codex", "--json"))
		if len(page.Sessions) == 1 && page.Sessions[0].Title != nil && *page.Sessions[0].Title == "Live title" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("CLI did not see the committed WAL title")
}

func TestMissingDataDirectoryStaysMissing(t *testing.T) {
	cfg := settings(t)
	cfg.DataDir = filepath.Join(cfg.DataDir, "absent")
	cfg.DBPath = filepath.Join(cfg.DataDir, "asx.db")
	d := depsFor(cfg)
	code, out, _ := invoke(t, d, "list")
	if code != 1 || len(out) != 0 {
		t.Fatal("missing directory query succeeded")
	}
	successful(t, d, "doctor", "--json")
	if _, err := os.Stat(cfg.DataDir); !os.IsNotExist(err) {
		t.Fatal("CLI created a missing directory")
	}
}

// A subtotal is null only when no turn contributed; a partial subtotal,
// including a real 0, is kept next to its unknown count.
func TestStatsSubtotalsDistinguishUnknownFromZero(t *testing.T) {
	all := statsView(store.StatsRow{Turns: 2, UnknownInputTokens: 2, UnknownOutputTokens: 2, UnknownCost: 2})
	if all.KnownInput != nil || all.KnownOutput != nil || all.KnownCost != nil {
		t.Fatalf("all unknown: %+v", all)
	}
	partial := statsView(store.StatsRow{Turns: 2, InputTokens: 0, OutputTokens: 5, CostUSD: 0, UnknownInputTokens: 1, UnknownOutputTokens: 1, UnknownCost: 1})
	if partial.KnownInput == nil || *partial.KnownInput != 0 || partial.KnownOutput == nil || *partial.KnownOutput != 5 || partial.KnownCost == nil || *partial.KnownCost != 0 {
		t.Fatalf("partial: %+v", partial)
	}
	// Input is known for no turn while output is: only input is unknown.
	split := statsView(store.StatsRow{Turns: 1, InputTokens: 7, UnknownOutputTokens: 1, UnknownCost: 1})
	if split.KnownInput == nil || *split.KnownInput != 7 || split.KnownOutput != nil {
		t.Fatalf("per-field: %+v", split)
	}
}

// A turn without any usage row makes every field incomplete; it must not
// disappear from a total computed over the rows that exist.
func TestShowTotalsCountTurnsWithoutUsage(t *testing.T) {
	turns := []model.Turn{{Seq: 0}, {Seq: 1}}
	got := totals(store.SessionDetail{Turns: turns, Usage: []model.Usage{{TurnSeq: 0, Key: "r", InputTokens: ptrTo(int64(7))}}})
	if got.Input.Known == nil || *got.Input.Known != 7 || got.Input.UnknownTurns != 1 || got.Output.Known != nil || got.Output.UnknownTurns != 2 {
		t.Fatalf("totals %+v", got)
	}
	if text := totalText(got.Input); text != "7 (1 turns unknown)" {
		t.Fatalf("text %q", text)
	}
}
func ptrTo[T any](v T) *T { return &v }

type countingReader struct {
	store.Reader
	pages int
}

func (r *countingReader) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	r.pages++
	return r.Reader.ListItems(ctx, q)
}

// show stops reading pages once stdout fails, in both formats.
func TestShowWriteFailureStopsReadingPages(t *testing.T) {
	s := memstore.New()
	defer s.Close()
	key := model.SessionKey{Agent: "example", NativeID: "large"}
	b := model.Batch{Sessions: []model.Session{{Key: key}}, Turns: []model.Turn{{Session: key, End: model.TurnCompleted}}}
	for i := 0; i < 4*store.DefaultPageSize; i++ {
		text := fmt.Sprintf("message-%04d", i)
		b.Items = append(b.Items, model.Item{Session: key, Seq: i, Text: &text, Kind: model.ItemAssistantMessage})
	}
	if err := s.Apply(context.Background(), store.SourceState{Ref: model.SourceRef{Agent: "example", Path: "/fixture.jsonl"}}, b); err != nil {
		t.Fatal(err)
	}
	// --limit 2 keeps each page far below the output buffer, so only the
	// flush before the next page can reveal the failure.
	for _, args := range [][]string{{"show", "example", "large"}, {"show", "example", "large", "--json"}, {"show", "example", "large", "--limit", "2"}, {"show", "example", "large", "--json", "--limit", "2"}} {
		r := &countingReader{Reader: s}
		d := depsFor(config.Config{})
		d.open = func(config.Config) (*service.Sessions, func() error, error) {
			return service.NewSessions(r), func() error { return nil }, nil
		}
		var stderr bytes.Buffer
		if code := run(context.Background(), args, failingWriter{}, &stderr, d); code != 1 || !strings.Contains(stderr.String(), "closed pipe") {
			t.Fatalf("%v: code=%d %s", args, code, stderr.String())
		}
		if r.pages != 1 {
			t.Fatalf("%v: read %d pages after stdout failed", args, r.pages)
		}
	}
}
