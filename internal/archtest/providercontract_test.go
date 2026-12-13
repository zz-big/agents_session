package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var sharedProviderPackages = map[string]bool{"linefile": true, "filesource": true, "assemble": true, "providertest": true, "all": true}

type providerSources struct {
	code, tests string
}

func providerContractProblems(name string, src providerSources) []string {
	if strings.Contains(src.code, "filesource.Layout") && !strings.Contains(src.tests, "providertest.Suite{") {
		return []string{fmt.Sprintf("internal/provider/%s is a file provider but never runs providertest.Suite", name)}
	}
	return nil
}

func TestFileProvidersRunTheProviderSuite(t *testing.T) {
	root, err := filepath.Abs("../../internal/provider")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, e := range entries {
		if !e.IsDir() || sharedProviderPackages[e.Name()] {
			continue
		}
		files, err := filepath.Glob(filepath.Join(root, e.Name(), "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		var src providerSources
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(f, "_test.go") {
				src.tests += string(data)
			} else {
				src.code += string(data)
			}
		}
		checked++
		for _, p := range providerContractProblems(e.Name(), src) {
			t.Error(p)
		}
	}
	if checked == 0 {
		t.Fatal("no provider packages checked")
	}
}

func TestProviderContractCheckerFlagsFileProvidersWithoutTheSuite(t *testing.T) {
	if got := providerContractProblems("x", providerSources{
		code:  "type Provider struct{ filesource.Layout }",
		tests: "providertest.RunFile(t, f, cs)",
	}); len(got) != 1 {
		t.Fatalf("problems %v", got)
	}
	if got := providerContractProblems("x", providerSources{
		code:  "type Provider struct{ filesource.Layout }",
		tests: "providertest.Suite{New: f, Contract: cs}.Run(t)",
	}); len(got) != 0 {
		t.Fatalf("problems %v", got)
	}
	if got := providerContractProblems("x", providerSources{code: "type Provider struct{ db *sql.DB }"}); len(got) != 0 {
		t.Fatalf("problems %v", got)
	}
}
