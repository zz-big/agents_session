package testkit

import (
	"path/filepath"
	"testing"

	"asx/internal/store"
	"asx/internal/store/sqlite"
)

func TempStore(t testing.TB) store.Store {
	t.Helper()
	s, err := sqlite.Open(filepath.Join(t.TempDir(), "asx.db"), sqlite.ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}
