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
	"asx/internal/projects"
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
			t.Run("discover and map paths", func(t *testing.T) {
				home, p, refs := setup(t, newProvider, c)
				if len(refs) != len(c.Files) {
					t.Fatalf("discovered %d sources, want %d", len(refs), len(c.Files))
				}
				for path, ref := range refs {
					got, ok := p.SourceFor(path)
					if !ok || got != ref {
						t.Fatalf("SourceFor(%s) = %v, %v", path, got, ok)
					}
				}
				if _, ok := p.SourceFor(filepath.Join(home, "unrelated.txt")); ok {
					t.Fatal("SourceFor accepted an unrelated path")
				}
			})

			t.Run("any batch size gives the same result", func(t *testing.T) {
				_, p, refs := setup(t, newProvider, c)
				base := parseAll(t, p, refs, 0)
				for _, mb := range []int64{1, 13, 256} {
					if got := parseAll(t, p, refs, mb); !reflect.DeepEqual(got, base) {
						t.Fatalf("MaxBytes=%d differs from unlimited parse", mb)
					}
				}
			})

			t.Run("turn ends only move forward", func(t *testing.T) {
				_, p, refs := setup(t, newProvider, c)
				for _, ref := range refs {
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
				home, p, refs := setup(t, newProvider, c)
				for path, ref := range refs {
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
				home, p, refs := setup(t, newProvider, c)
				base := parseAll(t, p, refs, 0)
				st := memstore.New()
				for path, ref := range refs {
					content := []byte(c.Files[rel(t, home, path)])
					write(t, path, nil)
					var cur model.Cursor
					step := max(7, len(content)/256)
					for i := 0; i < len(content); i += step {
						write(t, path, content[:min(i+step, len(content))])
						cur = drain(t, p, ref, cur, 0, st)
					}
				}
				if got := storetest.Dump(t, st); !reflect.DeepEqual(got, base) {
					t.Fatal("progressive parse differs from one-shot parse")
				}
			})

			t.Run("drained source yields nothing", func(t *testing.T) {
				_, p, refs := setup(t, newProvider, c)
				for _, ref := range refs {
					cur := drain(t, p, ref, nil, 0, memstore.New())
					res := parse(t, p, ref, cur, 0)
					if res.More || res.Reset || !bytes.Equal(res.Next, cur) || !reflect.DeepEqual(res.Batch, model.Batch{}) {
						t.Fatalf("re-parse of drained source returned %+v", res)
					}
				}
			})

			t.Run("project ownership agrees with the parse", func(t *testing.T) {
				_, p, refs := setup(t, newProvider, c)
				if err := ownershipConflict(context.Background(), t.TempDir(), p, refs); err != nil {
					t.Fatal(err)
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
				_, p, refs := setup(t, newProvider, c)
				for _, ref := range refs {
					if a, b := parse(t, p, ref, nil, 0), parse(t, p, ref, nil, 0); !reflect.DeepEqual(a, b) {
						t.Fatal("two parses from nil differ")
					}
				}
			})

			t.Run("malformed cursors never panic or error", func(t *testing.T) {
				_, p, refs := setup(t, newProvider, c)
				for _, ref := range refs {
					valid := drain(t, p, ref, nil, 0, memstore.New())
					EachMutation(valid, func(bad model.Cursor) bool {
						checkCursor(t, p, ref, bad)
						return !t.Failed()
					})
				}
			})

			t.Run("cursor that no longer fits resets", func(t *testing.T) {
				_, p, refs := setup(t, newProvider, c)
				for path, ref := range refs {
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
				home, p, refs := setup(t, newProvider, c)
				freeze(t, home)
				before := treeState(t, home)
				ctx := context.Background()
				if _, err := p.Detect(ctx); err != nil {
					t.Fatalf("Detect on a read-only home: %v", err)
				}
				if _, err := p.WatchRoots(ctx); err != nil {
					t.Fatalf("WatchRoots on a read-only home: %v", err)
				}
				if _, err := p.Discover(ctx); err != nil {
					t.Fatalf("Discover on a read-only home: %v", err)
				}
				for _, ref := range refs {
					if _, err := p.Fingerprint(ctx, ref); err != nil {
						t.Fatalf("Fingerprint on a read-only home: %v", err)
					}
					if _, err := p.DescribeProject(ctx, ref); err != nil && !errors.Is(err, provider.ErrProjectUnknown) {
						t.Fatalf("DescribeProject on a read-only home: %v", err)
					}
					drain(t, p, ref, nil, 0, memstore.New())
				}
				if after := treeState(t, home); !reflect.DeepEqual(after, before) {
					t.Fatalf("agent home changed:\nbefore %v\nafter  %v", before, after)
				}
			})
		})
	}
}

func ownershipConflict(ctx context.Context, dataDir string, p provider.Provider, refs map[string]model.SourceRef) error {
	m, err := projects.New(dataDir, []provider.Provider{p})
	if err != nil {
		return err
	}
	if _, err := m.Select(ctx, []string{string(filepath.Separator)}); err != nil {
		return err
	}
	st := memstore.New()
	paths := make([]string, 0, len(refs))
	for path := range refs {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		ref := refs[path]
		lease, err := m.Admit(ctx, p, ref)
		if errors.Is(err, projects.ErrExcluded) {
			continue
		}
		if err != nil {
			return err
		}
		var cur model.Cursor
		for {
			res, err := m.Parse(ctx, lease, p, cur, provider.Limits{})
			if err != nil {
				return fmt.Errorf("%s: %w", ref.Path, err)
			}
			state := store.SourceState{Ref: ref, Cursor: res.Next, ParserVersion: p.Info().ParserVersion}
			err = m.Apply(lease, res.Batch, func(b model.Batch) error { return st.Apply(ctx, state, b) })
			if err != nil {
				return fmt.Errorf("%s: project ownership disagrees with the parse: %w", ref.Path, err)
			}
			cur = res.Next
			if !res.More || res.Reset {
				break
			}
		}
	}
	return nil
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
	found, err := p.Discover(context.Background())
	if err != nil {
		f.Fatal(err)
	}
	refs := map[string]model.SourceRef{}
	for _, ref := range found {
		refs[ref.Path] = ref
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

func setup(t *testing.T, newProvider func(string) provider.Provider, c FileCase) (string, provider.Provider, map[string]model.SourceRef) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for r, content := range c.Files {
		write(t, filepath.Join(home, r), []byte(content))
	}
	p := newProvider(home)
	found, err := p.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string]model.SourceRef{}
	for _, ref := range found {
		refs[ref.Path] = ref
	}
	return home, p, refs
}

func parseAll(t *testing.T, p provider.Provider, refs map[string]model.SourceRef, maxBytes int64) storetest.Snapshot {
	t.Helper()
	st := memstore.New()
	paths := make([]string, 0, len(refs))
	for path := range refs {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		drain(t, p, refs[path], nil, maxBytes, st)
	}
	return storetest.Dump(t, st)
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
