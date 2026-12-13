package linefile

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCountClassifiesEveryCompleteLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	if err := os.WriteFile(path, []byte("h\nh\ni\nnew\n\nh-partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := Catalog{
		Kind:  func(line []byte) (string, bool) { s := string(line[:len(line)-1]); return s, s != "" },
		Roles: map[string]Role{"h": Handled, "i": Ignored},
	}
	got := NewCensus()
	if err := c.Count(context.Background(), path, nil, got); err != nil {
		t.Fatal(err)
	}
	want := &Census{Sources: 1, Lines: 5, Undecodable: 1, Handled: map[string]int{"h": 2}, Ignored: map[string]int{"i": 1}, Unknown: map[string]int{"new": 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("census %+v", got)
	}
}
