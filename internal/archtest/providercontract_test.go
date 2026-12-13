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
	var out []string
	if strings.Contains(src.tests, "providertest.RunFile(") && !strings.Contains(src.tests, "providertest.Coverage(") {
		out = append(out, fmt.Sprintf("internal/provider/%s runs providertest.RunFile but never providertest.Coverage", name))
	}
	if strings.Contains(src.code, ") CatalogFor(") && !strings.Contains(src.tests, "providertest.Catalog(") {
		out = append(out, fmt.Sprintf("internal/provider/%s declares a record catalog but never runs providertest.Catalog", name))
	}
	return out
}

func TestFileProvidersRunCoverageAndCatalogChecks(t *testing.T) {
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

func TestProviderContractCheckerFlagsMissingChecks(t *testing.T) {
	got := providerContractProblems("x", providerSources{
		code:  "func (p *Provider) CatalogFor(ref model.SourceRef)",
		tests: "providertest.RunFile(t, f, cs)",
	})
	if len(got) != 2 {
		t.Fatalf("problems %v", got)
	}
	if got := providerContractProblems("x", providerSources{
		code:  "func (p *Provider) CatalogFor(ref model.SourceRef)",
		tests: "providertest.RunFile(t, f, cs)\nprovidertest.Coverage(t, f, cs)\nprovidertest.Catalog(t, f, cs, c)",
	}); len(got) != 0 {
		t.Fatalf("problems %v", got)
	}
}
