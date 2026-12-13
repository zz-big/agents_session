package providertest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"testing"

	"asx/internal/memstore"
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/store"
	"asx/internal/store/storetest"
)

var update = flag.Bool("update", false, "rewrite golden files")

type FileCase struct {
	Name  string
	Files map[string]string
}

func RunFile(t *testing.T, newProvider func(home string) provider.Provider, cases []FileCase) {
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Run("inventory, route and stat agree", func(t *testing.T) {
				home, p, units := setup(t, newProvider, c)
				if len(units) != len(c.Files) {
					t.Fatalf("inventory has %d units, want %d", len(units), len(c.Files))
				}
				for path, u := range units {
					if !u.Mode.Valid() {
						t.Fatalf("%s has invalid mode %d", path, u.Mode)
					}
					if r := p.Route(path); !slices.Contains(r.Refs, u.Ref) {
						t.Fatalf("Route(%s) = %+v, want it to contain %v", path, r, u.Ref)
					}
					got, err := p.Stat(context.Background(), u.Ref)
					if err != nil || got != u {
						t.Fatalf("Stat(%v) = %+v, %v; inventory has %+v", u.Ref, got, err, u)
					}
				}
				if r := p.Route(filepath.Join(home, "unrelated.txt")); len(r.Refs) != 0 || r.Rescan {
					t.Fatalf("Route of an unrelated path = %+v", r)
				}
			})

			t.Run("whole-unit modes parse in one call", func(t *testing.T) {
				_, p, units := setup(t, newProvider, c)
				for _, u := range units {
					if u.Mode == provider.Incremental {
						continue
					}
					res := parse(t, p, u.Ref, nil, 0)
					if res.More || res.Reset {
						t.Fatalf("%s mode %d returned More=%v Reset=%v", u.Ref.Path, u.Mode, res.More, res.Reset)
					}
					b := res.Batch
					if u.Mode == provider.Annotation && len(b.Sessions)+len(b.Turns)+len(b.Items)+len(b.ToolCalls)+len(b.Usage)+len(b.Attachments) > 0 {
						t.Fatalf("annotation %s produced rows other than titles and diagnostics", u.Ref.Path)
					}
				}
			})

			t.Run("any batch size gives the same result", func(t *testing.T) {
				_, p, units := setup(t, newProvider, c)
				base := parseAll(t, p, units, 0)
				for _, mb := range []int64{1, 13, 256} {
					if got := parseAll(t, p, units, mb); !reflect.DeepEqual(got, base) {
						t.Fatalf("MaxBytes=%d differs from unlimited parse", mb)
					}
				}
			})

			t.Run("turn ends only move forward", func(t *testing.T) {
				_, p, units := setup(t, newProvider, c)
				for _, ref := range incremental(units) {
					last := map[[2]any]model.Turn{}
					var cur model.Cursor
					for {
						res := parse(t, p, ref, cur, 1)
						for _, turn := range res.Batch.Turns {
							k := [2]any{turn.Session, turn.Seq}
							if prev, ok := last[k]; ok {
								if problem := turnEndProblem(prev, turn); problem != "" {
									t.Errorf("%s turn %d: %s", turn.Session.NativeID, turn.Seq, problem)
								}
							}
							last[k] = turn
						}
						if !res.More {
							break
						}
						cur = res.Next
					}
				}
			})

			t.Run("MaxBytes bounds each batch", func(t *testing.T) {
				home, p, units := setup(t, newProvider, c)
				for path, ref := range incremental(units) {
					lines := bytes.Count([]byte(c.Files[rel(t, home, path)]), []byte("\n"))
					var cur model.Cursor
					for i := 1; i <= lines; i++ {
						res := parse(t, p, ref, cur, 1)
						if res.Reset || len(res.Next) == 0 || bytes.Equal(res.Next, cur) {
							t.Fatalf("call %d of %d made no progress: %+v", i, lines, res)
						}
						if res.More != (i < lines) {
							t.Fatalf("call %d of %d: More = %v", i, lines, res.More)
						}
						cur = res.Next
					}
				}
			})

			t.Run("progressive appends never reset", func(t *testing.T) {
				home, p, units := setup(t, newProvider, c)
				base := parseAll(t, p, units, 0)
				st := memstore.New()
				for _, path := range sortedPaths(units) {
					u := units[path]
					if u.Mode != provider.Incremental {
						apply(t, p, u, 0, st)
						continue
					}
					content := []byte(c.Files[rel(t, home, path)])
					write(t, path, nil)
					var cur model.Cursor
					step := max(7, len(content)/256)
					for i := 0; i < len(content); i += step {
						write(t, path, content[:min(i+step, len(content))])
						cur = drain(t, p, u.Ref, cur, 0, st)
					}
				}
				if got := storetest.Dump(t, st); !reflect.DeepEqual(got, base) {
					t.Fatal("progressive parse differs from one-shot parse")
				}
			})

			t.Run("drained source yields nothing", func(t *testing.T) {
				_, p, units := setup(t, newProvider, c)
				for _, ref := range incremental(units) {
					cur := drain(t, p, ref, nil, 0, memstore.New())
					res := parse(t, p, ref, cur, 0)
					if res.More || res.Reset || !bytes.Equal(res.Next, cur) || !reflect.DeepEqual(res.Batch, model.Batch{}) {
						t.Fatalf("re-parse of drained source returned %+v", res)
					}
				}
			})

			t.Run("project ownership agrees with the parse", func(t *testing.T) {
				_, p, units := setup(t, newProvider, c)
				for _, path := range sortedPaths(units) {
					if problem := ownershipProblem(t, p, units[path]); problem != "" {
						t.Errorf("%s: %s", path, problem)
					}
				}
			})

			t.Run("snapshot invariants hold", func(t *testing.T) {
				for _, problem := range invariantProblems(Parse(t, newProvider, c)) {
					t.Error(problem)
				}
			})

			t.Run("snapshot does not depend on home", func(t *testing.T) {
				if a, b := Parse(t, newProvider, c), Parse(t, newProvider, c); !reflect.DeepEqual(a, b) {
					t.Fatal("same fixture under two homes gives different snapshots")
				}
			})

			t.Run("parse is deterministic", func(t *testing.T) {
				_, p, units := setup(t, newProvider, c)
				for _, u := range units {
					if a, b := parse(t, p, u.Ref, nil, 0), parse(t, p, u.Ref, nil, 0); !reflect.DeepEqual(a, b) {
						t.Fatal("two parses from nil differ")
					}
				}
			})

			t.Run("malformed cursors never panic or error", func(t *testing.T) {
				_, p, units := setup(t, newProvider, c)
				for _, ref := range incremental(units) {
					valid := drain(t, p, ref, nil, 0, memstore.New())
					EachMutation(valid, func(bad model.Cursor) bool {
						checkCursor(t, p, ref, bad)
						return !t.Failed()
					})
				}
			})

			t.Run("cursor that no longer fits resets", func(t *testing.T) {
				_, p, units := setup(t, newProvider, c)
				for path, ref := range incremental(units) {
					cur := drain(t, p, ref, nil, 0, memstore.New())
					orig, _ := os.ReadFile(path)
					if len(orig) < 2 {
						t.Fatal("fixture too small")
					}
					write(t, path, orig[:len(orig)/2])
					wantReset(t, p, ref, cur, "truncated file")
					flipped := append([]byte(nil), orig...)
					flipped[0] ^= 0x20
					write(t, path, flipped)
					wantReset(t, p, ref, cur, "rewritten prefix")
					write(t, path, orig)
					wantReset(t, p, ref, model.Cursor("not a cursor"), "garbage cursor")
				}
			})

			t.Run("agent files are only read", func(t *testing.T) {
				home, p, units := setup(t, newProvider, c)
				freeze(t, home)
				before := treeState(t, home)
				ctx := context.Background()
				if _, err := p.Detect(ctx); err != nil {
					t.Fatalf("Detect on a read-only home: %v", err)
				}
				if _, err := p.Inventory(ctx); err != nil {
					t.Fatalf("Inventory on a read-only home: %v", err)
				}
				for _, u := range units {
					if _, err := p.Stat(ctx, u.Ref); err != nil {
						t.Fatalf("Stat on a read-only home: %v", err)
					}
					if u.Mode.Session() {
						if _, err := p.Identify(ctx, u.Ref); err != nil && !errors.Is(err, provider.ErrProjectUnknown) {
							t.Fatalf("Identify on a read-only home: %v", err)
						}
					}
					apply(t, p, u, 0, memstore.New())
				}
				if after := treeState(t, home); !reflect.DeepEqual(after, before) {
					t.Fatalf("agent home changed:\nbefore %v\nafter  %v", before, after)
				}
			})
		})
	}
}

func ownershipProblem(t *testing.T, p provider.Provider, u provider.Unit) string {
	t.Helper()
	if !u.Mode.Session() {
		return ""
	}
	project, err := p.Identify(context.Background(), u.Ref)
	if errors.Is(err, provider.ErrProjectUnknown) {
		return ""
	}
	if err != nil {
		return fmt.Sprintf("Identify: %v", err)
	}
	if project.Session.NativeID == "" || project.Session.Agent != u.Ref.Agent || (project.Cwd == "" && project.ParentID == "") || (project.Cwd != "" && !filepath.IsAbs(project.Cwd)) {
		return fmt.Sprintf("invalid ownership %+v", project)
	}
	st := memstore.New()
	apply(t, p, u, 0, st)
	for _, s := range storetest.Dump(t, st).Sessions {
		got := s.Session
		if got.Key != project.Session {
			return fmt.Sprintf("parse gives session %v, ownership says %v", got.Key, project.Session)
		}
		if project.Cwd != "" && got.Cwd != nil && filepath.Clean(*got.Cwd) != filepath.Clean(project.Cwd) {
			return fmt.Sprintf("parse gives cwd %q, ownership says %q", *got.Cwd, project.Cwd)
		}
	}
	return ""
}

func incremental(units map[string]provider.Unit) map[string]model.SourceRef {
	out := map[string]model.SourceRef{}
	for path, u := range units {
		if u.Mode == provider.Incremental {
			out[path] = u.Ref
		}
	}
	return out
}

func sortedPaths(units map[string]provider.Unit) []string {
	paths := make([]string, 0, len(units))
	for path := range units {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

func freeze(t *testing.T, home string) {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(home, func(path string, d os.DirEntry, err error) error {
		paths = append(paths, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, path := range paths {
			os.Chmod(path, 0o755)
		}
	})
	for i := len(paths) - 1; i >= 0; i-- {
		mode := os.FileMode(0o444)
		if fi, err := os.Lstat(paths[i]); err == nil && fi.IsDir() {
			mode = 0o555
		}
		if err := os.Chmod(paths[i], mode); err != nil {
			t.Fatal(err)
		}
	}
}

func treeState(t *testing.T, home string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(home, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		state := fmt.Sprintf("%v %d %d", fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		if fi.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			state += fmt.Sprintf(" %x", sha256.Sum256(data))
		}
		out[rel(t, home, path)] = state
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

const MaxMutationPositions = 64

func EachMutation(valid model.Cursor, fn func(model.Cursor) bool) {
	for _, g := range []string{"x", "\x00\xff", "-1"} {
		if !fn(model.Cursor(g)) {
			return
		}
	}
	for _, i := range samplePositions(len(valid)) {
		var muts []model.Cursor
		if i > 0 && i < len(valid) {
			muts = append(muts, append(model.Cursor(nil), valid[:i]...))
		}
		if i < len(valid) {
			m := append(model.Cursor(nil), valid...)
			m[i] ^= 0x01
			muts = append(muts, m)
		}
		for _, ins := range []string{"-", "99999999999"} {
			muts = append(muts, append(append(append(model.Cursor(nil), valid[:i]...), ins...), valid[i:]...))
		}
		for _, m := range muts {
			if !fn(m) {
				return
			}
		}
	}
}

func samplePositions(n int) []int {
	if n+1 <= MaxMutationPositions {
		out := make([]int, n+1)
		for i := range out {
			out[i] = i
		}
		return out
	}
	out := make([]int, MaxMutationPositions)
	for k := range out {
		out[k] = k * n / (MaxMutationPositions - 1)
	}
	return out
}

func FuzzCursor(f *testing.F, newProvider func(home string) provider.Provider, c FileCase) {
	home, p, refs := setupF(f, newProvider, c)
	_ = home
	for _, ref := range refs {
		valid := drainF(f, p, ref)
		EachMutation(valid, func(m model.Cursor) bool {
			f.Add([]byte(m))
			return true
		})
	}
	f.Fuzz(func(t *testing.T, cur []byte) {
		for _, ref := range refs {
			checkCursor(t, p, ref, model.Cursor(cur))
		}
	})
}

func checkCursor(t *testing.T, p provider.Provider, ref model.SourceRef, cur model.Cursor) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Parse panicked on cursor %q: %v", cur, r)
		}
	}()
	res, err := p.Parse(context.Background(), ref, cur, provider.Limits{})
	if err != nil {
		t.Fatalf("Parse returned an error for cursor %q (want Reset or data): %v", cur, err)
	}
	checkResult(t, ref, res, cur)
}

func setupF(f *testing.F, newProvider func(string) provider.Provider, c FileCase) (string, provider.Provider, map[string]model.SourceRef) {
	f.Helper()
	home, err := filepath.EvalSymlinks(f.TempDir())
	if err != nil {
		f.Fatal(err)
	}
	for r, content := range c.Files {
		path := filepath.Join(home, r)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			f.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			f.Fatal(err)
		}
	}
	p := newProvider(home)
	inv, err := p.Inventory(context.Background())
	if err != nil {
		f.Fatal(err)
	}
	refs := map[string]model.SourceRef{}
	for _, u := range inv.Units {
		if u.Mode == provider.Incremental {
			refs[u.Ref.Path] = u.Ref
		}
	}
	return home, p, refs
}

func drainF(f *testing.F, p provider.Provider, ref model.SourceRef) model.Cursor {
	var cur model.Cursor
	for {
		res, err := p.Parse(context.Background(), ref, cur, provider.Limits{})
		if err != nil || res.Reset {
			f.Fatalf("seed parse failed: err=%v reset=%v", err, res.Reset)
		}
		checkResult(f, ref, res, cur)
		cur = res.Next
		if !res.More {
			return cur
		}
	}
}

func Parse(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) storetest.Snapshot {
	t.Helper()
	home, p, refs := setup(t, newProvider, c)
	snap := parseAll(t, p, refs, 0)
	for i := range snap.Diagnostics {
		snap.Diagnostics[i].Source.Path = rel(t, home, snap.Diagnostics[i].Source.Path)
	}
	return snap
}

func Golden(t *testing.T, path string, v any) {
	t.Helper()
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from output (run with -update to accept)", path)
	}
}

func setup(t *testing.T, newProvider func(string) provider.Provider, c FileCase) (string, provider.Provider, map[string]provider.Unit) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for r, content := range c.Files {
		write(t, filepath.Join(home, r), []byte(content))
	}
	p := newProvider(home)
	inv, err := p.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	units := map[string]provider.Unit{}
	for _, u := range inv.Units {
		units[u.Ref.Path] = u
	}
	return home, p, units
}

func parseAll(t *testing.T, p provider.Provider, units map[string]provider.Unit, maxBytes int64) storetest.Snapshot {
	t.Helper()
	st := memstore.New()
	for _, path := range sortedPaths(units) {
		apply(t, p, units[path], maxBytes, st)
	}
	return storetest.Dump(t, st)
}

func apply(t *testing.T, p provider.Provider, u provider.Unit, maxBytes int64, st *memstore.Store) {
	t.Helper()
	if u.Mode == provider.Incremental {
		drain(t, p, u.Ref, nil, maxBytes, st)
		return
	}
	res := parse(t, p, u.Ref, nil, 0)
	state := store.SourceState{Ref: u.Ref, Fingerprint: u.Fingerprint, ParserVersion: p.Info().ParserVersion}
	write := st.Apply
	if u.Mode == provider.Replace {
		write = st.Replace
	}
	if err := write(context.Background(), state, res.Batch); err != nil {
		t.Fatal(err)
	}
}

func drain(t *testing.T, p provider.Provider, ref model.SourceRef, cur model.Cursor, maxBytes int64, st *memstore.Store) model.Cursor {
	t.Helper()
	for i := 0; ; i++ {
		res := parse(t, p, ref, cur, maxBytes)
		if res.Reset {
			t.Fatalf("unexpected Reset for %s", ref.Path)
		}
		if err := st.Apply(context.Background(), store.SourceState{Ref: ref, Cursor: res.Next, ParserVersion: p.Info().ParserVersion}, res.Batch); err != nil {
			t.Fatal(err)
		}
		cur = res.Next
		if !res.More {
			return cur
		}
		if i > 1_000_000 {
			t.Fatal("parse loop does not terminate")
		}
	}
}

func parse(t *testing.T, p provider.Provider, ref model.SourceRef, cur model.Cursor, maxBytes int64) provider.ParseResult {
	t.Helper()
	res, err := p.Parse(context.Background(), ref, cur, provider.Limits{MaxBytes: maxBytes})
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, ref, res, cur)
	return res
}

func checkResult(t testing.TB, ref model.SourceRef, res provider.ParseResult, from model.Cursor) {
	t.Helper()
	if problem := resultProblem(ref, res, from); problem != "" {
		t.Fatal(problem)
	}
}

func resultProblem(ref model.SourceRef, res provider.ParseResult, from model.Cursor) string {
	if res.Reset && (res.More || len(res.Next) != 0 || !reflect.DeepEqual(res.Batch, model.Batch{})) {
		return fmt.Sprintf("Reset must come alone, got %+v", res)
	}
	if res.More && (len(res.Next) == 0 || bytes.Equal(res.Next, from)) {
		return fmt.Sprintf("More without progress from cursor %q", from)
	}
	for _, d := range res.Batch.Diagnostics {
		if d.Source != ref {
			return fmt.Sprintf("diagnostic %q names source %+v, want the parsed source %+v", d.Key, d.Source, ref)
		}
		if !slices.Contains(model.DiagnosticCodes, d.Code) {
			return fmt.Sprintf("diagnostic %q has unknown code %q", d.Key, d.Code)
		}
	}
	return ""
}

func wantReset(t *testing.T, p provider.Provider, ref model.SourceRef, cur model.Cursor, why string) {
	t.Helper()
	if res := parse(t, p, ref, cur, 0); !res.Reset {
		t.Fatalf("%s: want Reset, got %+v", why, res)
	}
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func rel(t *testing.T, home, path string) string {
	t.Helper()
	r, err := filepath.Rel(home, path)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(r)
}

func endRank(e model.TurnEnd) int {
	switch e {
	case model.TurnOpen:
		return 0
	case model.TurnUnknown:
		return 1
	default:
		return 2
	}
}

func turnEndProblem(prev, next model.Turn) string {
	switch {
	case endRank(next.End) < endRank(prev.End):
		return fmt.Sprintf("end went back from %s to %s", prev.End, next.End)
	case endRank(prev.End) == 2 && next.End != prev.End:
		return fmt.Sprintf("final end %s changed to %s", prev.End, next.End)
	case prev.EndedAt != nil && next.EndedAt == nil:
		return "end time was cleared"
	}
	return ""
}
