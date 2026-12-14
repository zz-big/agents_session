package projects

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/testkit"
)

func TestAGrowingSourceWithTheSameProjectKeepsTheResolvedCatalog(t *testing.T) {
	p := testkit.NewProvider(t.TempDir())
	if err := os.MkdirAll(p.Root(), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.Root(), "a.log")
	if err := os.WriteFile(path, []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := New(t.TempDir(), []provider.Provider{p})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Select(context.Background(), []string{p.Root()}); err != nil {
		t.Fatal(err)
	}
	admit := func() {
		t.Helper()
		u, err := p.Stat(context.Background(), model.SourceRef{Agent: testkit.Agent, Path: path})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Admit(context.Background(), p, u); err != nil {
			t.Fatal(err)
		}
	}
	admit()
	before := reflect.ValueOf(m.resolved).Pointer()
	if err := os.WriteFile(path, []byte("first\nsecond\n"), 0600); err != nil {
		t.Fatal(err)
	}
	admit()
	if m.resolved == nil || reflect.ValueOf(m.resolved).Pointer() != before {
		t.Fatal("resolved catalog rebuilt for a source whose project did not change")
	}
}
