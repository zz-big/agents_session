package providertest

import (
	"os"
	"path/filepath"
	"testing"

	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

type Suite struct {
	New      func(home string) provider.Provider
	Contract []FileCase
	Golden   []FileCase
	Coverage []FileCase
	Catalog  *CatalogCheck
}

func (s Suite) Run(t *testing.T) {
	t.Helper()
	if problems := s.problems(t.TempDir()); len(problems) > 0 {
		for _, p := range problems {
			t.Error(p)
		}
		t.FailNow()
	}
	coverage := s.Coverage
	if coverage == nil {
		coverage = s.Contract
	}
	t.Run("contract", func(t *testing.T) { RunFile(t, s.New, s.Contract) })
	for _, c := range s.Golden {
		t.Run("golden/"+c.Name, func(t *testing.T) {
			Golden(t, filepath.Join("testdata", c.Name+".golden.json"), Parse(t, s.New, c))
		})
	}
	t.Run("coverage", func(t *testing.T) { Coverage(t, s.New, coverage) })
	if s.Catalog != nil {
		t.Run("catalog", func(t *testing.T) { Catalog(t, s.New, coverage, *s.Catalog) })
	}
}

func (s Suite) problems(home string) []string {
	if s.New == nil || len(s.Contract) == 0 {
		return []string{"suite needs a provider factory and contract cases"}
	}
	c, ok := s.New(home).(linefile.Cataloged)
	declares := ok && len(c.Catalogs()) > 0
	switch {
	case declares && s.Catalog == nil:
		return []string{"provider declares a record catalog but the suite has no catalog check"}
	case !declares && s.Catalog != nil:
		return []string{"suite checks a record catalog the provider does not declare"}
	}
	return nil
}

func Fixture(t testing.TB, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func WriteHome(t testing.TB, files map[string]string) string {
	t.Helper()
	home := t.TempDir()
	for name, data := range files {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}
