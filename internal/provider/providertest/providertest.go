package providertest

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/store"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
)

var update = flag.Bool("update", false, "rewrite golden files")

type FileCase struct {
	Name          string
	Files         map[string]string
	Encode        func(plain []byte) []byte
	CanonicalPath func(string) string
}

func (c FileCase) encode(plain []byte) []byte {
	if c.Encode == nil {
		return plain
	}
	return c.Encode(plain)
}

func Parse(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) storetest.Snapshot {
	t.Helper()
	home, p, refs := setup(t, newProvider, c)
	snap := parseAll(t, p, refs, 0)
	for i := range snap.Diagnostics {
		snap.Diagnostics[i].Source.Path = rel(t, home, snap.Diagnostics[i].Source.Path)
		if c.CanonicalPath != nil {
			snap.Diagnostics[i].Source.Path = c.CanonicalPath(snap.Diagnostics[i].Source.Path)
		}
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

func setup(t testing.TB, newProvider func(string) provider.Provider, c FileCase) (string, provider.Provider, map[string]provider.Unit) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for r, content := range c.Files {
		write(t, filepath.Join(home, r), c.encode([]byte(content)))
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
	st := testkit.TempStore(t)
	for _, path := range sortedPaths(units) {
		apply(t, p, units[path], maxBytes, st)
	}
	return storetest.Dump(t, st)
}

func apply(t *testing.T, p provider.Provider, u provider.Unit, maxBytes int64, st store.Store) {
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

func Drain(t testing.TB, p provider.Provider, ref model.SourceRef, st store.Store) {
	t.Helper()
	drain(t, p, ref, nil, 1, st)
}

func drain(t testing.TB, p provider.Provider, ref model.SourceRef, cur model.Cursor, maxBytes int64, st store.Store) model.Cursor {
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

func parse(t testing.TB, p provider.Provider, ref model.SourceRef, cur model.Cursor, maxBytes int64) provider.ParseResult {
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
	if err := res.Batch.Check(); err != nil {
		return fmt.Sprintf("batch violates the capture spec: %v", err)
	}
	if res.More && (len(res.Next) == 0 || bytes.Equal(res.Next, from)) {
		return fmt.Sprintf("More without progress from cursor %q", from)
	}
	for _, d := range res.Batch.Diagnostics {
		if d.Source != ref {
			return fmt.Sprintf("diagnostic %q names source %+v, want the parsed source %+v", d.Key, d.Source, ref)
		}
	}
	return ""
}

func write(t testing.TB, path string, data []byte) {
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
