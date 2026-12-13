package providertest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
)

var fileChecks = []struct {
	name string
	run  func(t *testing.T, newProvider func(home string) provider.Provider, c FileCase)
}{
	{"inventory, route and stat agree", checkUnitsAgree},
	{"whole-unit modes parse in one call", checkWholeUnitsParseOnce},
	{"any batch size gives the same result", checkBatchSizeIndependence},
	{"turn ends only move forward", checkTurnEndsMoveForward},
	{"MaxBytes bounds each batch", checkMaxBytesBoundsBatches},
	{"progressive appends never reset", checkProgressiveAppends},
	{"drained source yields nothing", checkDrainedSourceIsEmpty},
	{"project ownership agrees with the parse", checkOwnership},
	{"snapshot invariants hold", checkInvariants},
	{"snapshot does not depend on home", checkHomeIndependence},
	{"parse is deterministic", checkDeterminism},
	{"malformed cursors never panic or error", checkMalformedCursors},
	{"cursor that no longer fits resets", checkStaleCursorsReset},
	{"agent files are only read", checkReadOnly},
}

func RunFile(t *testing.T, newProvider func(home string) provider.Provider, cases []FileCase) {
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			for _, check := range fileChecks {
				t.Run(check.name, func(t *testing.T) { check.run(t, newProvider, c) })
			}
		})
	}
}

func checkUnitsAgree(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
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
}

func checkWholeUnitsParseOnce(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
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
}

func checkBatchSizeIndependence(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	_, p, units := setup(t, newProvider, c)
	base := parseAll(t, p, units, 0)
	for _, mb := range []int64{1, 13, 256} {
		if got := parseAll(t, p, units, mb); !reflect.DeepEqual(got, base) {
			t.Fatalf("MaxBytes=%d differs from unlimited parse", mb)
		}
	}
}

func checkTurnEndsMoveForward(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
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
}

func checkMaxBytesBoundsBatches(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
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
}

func checkProgressiveAppends(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	home, p, units := setup(t, newProvider, c)
	base := parseAll(t, p, units, 0)
	st := testkit.TempStore(t)
	for _, path := range sortedPaths(units) {
		u := units[path]
		if u.Mode != provider.Incremental {
			apply(t, p, u, 0, st)
			continue
		}
		content := []byte(c.Files[rel(t, home, path)])
		write(t, path, c.encode(nil))
		var cur model.Cursor
		step := max(7, len(content)/256)
		for i := 0; i < len(content); i += step {
			write(t, path, c.encode(content[:min(i+step, len(content))]))
			cur = drain(t, p, u.Ref, cur, 0, st)
		}
	}
	if got := storetest.Dump(t, st); !reflect.DeepEqual(got, base) {
		t.Fatal("progressive parse differs from one-shot parse")
	}
}

func checkDrainedSourceIsEmpty(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	_, p, units := setup(t, newProvider, c)
	for _, ref := range incremental(units) {
		cur := drain(t, p, ref, nil, 0, testkit.TempStore(t))
		res := parse(t, p, ref, cur, 0)
		if res.More || res.Reset || !bytes.Equal(res.Next, cur) || !reflect.DeepEqual(res.Batch, model.Batch{}) {
			t.Fatalf("re-parse of drained source returned %+v", res)
		}
	}
}

func checkOwnership(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	_, p, units := setup(t, newProvider, c)
	for _, path := range sortedPaths(units) {
		if problem := ownershipProblem(t, p, units[path]); problem != "" {
			t.Errorf("%s: %s", path, problem)
		}
	}
}

func checkInvariants(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	for _, problem := range invariantProblems(Parse(t, newProvider, c)) {
		t.Error(problem)
	}
}

func checkHomeIndependence(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	if a, b := Parse(t, newProvider, c), Parse(t, newProvider, c); !reflect.DeepEqual(a, b) {
		t.Fatal("same fixture under two homes gives different snapshots")
	}
}

func checkDeterminism(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	_, p, units := setup(t, newProvider, c)
	for _, u := range units {
		if a, b := parse(t, p, u.Ref, nil, 0), parse(t, p, u.Ref, nil, 0); !reflect.DeepEqual(a, b) {
			t.Fatal("two parses from nil differ")
		}
	}
}

func checkMalformedCursors(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	_, p, units := setup(t, newProvider, c)
	for _, ref := range incremental(units) {
		valid := drain(t, p, ref, nil, 0, testkit.TempStore(t))
		eachMutation(valid, func(bad model.Cursor) bool {
			checkCursor(t, p, ref, bad)
			return !t.Failed()
		})
	}
}

func checkStaleCursorsReset(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
	home, p, units := setup(t, newProvider, c)
	for path, ref := range incremental(units) {
		cur := drain(t, p, ref, nil, 0, testkit.TempStore(t))
		orig := []byte(c.Files[rel(t, home, path)])
		if len(orig) < 2 {
			t.Fatal("fixture too small")
		}
		write(t, path, c.encode(orig[:len(orig)/2]))
		wantReset(t, p, ref, cur, "truncated file")
		flipped := append([]byte(nil), orig...)
		flipped[0] ^= 0x20
		write(t, path, c.encode(flipped))
		wantReset(t, p, ref, cur, "rewritten prefix")
		write(t, path, c.encode(orig))
		wantReset(t, p, ref, model.Cursor("not a cursor"), "garbage cursor")
	}
}

func checkReadOnly(t *testing.T, newProvider func(home string) provider.Provider, c FileCase) {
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
		apply(t, p, u, 0, testkit.TempStore(t))
	}
	if after := treeState(t, home); !reflect.DeepEqual(after, before) {
		t.Fatalf("agent home changed:\nbefore %v\nafter  %v", before, after)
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
	if err := project.Check(u.Ref.Agent); err != nil {
		return fmt.Sprintf("invalid ownership %+v: %v", project, err)
	}
	st := testkit.TempStore(t)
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

func wantReset(t *testing.T, p provider.Provider, ref model.SourceRef, cur model.Cursor, why string) {
	t.Helper()
	if res := parse(t, p, ref, cur, 0); !res.Reset {
		t.Fatalf("%s: want Reset, got %+v", why, res)
	}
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
