package archtest

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var sharedProviderPackages = map[string]bool{"linefile": true, "filesource": true, "assemble": true, "providertest": true, "all": true}

type providerSources struct {
	files map[string]string
	tests string
}

type placement struct {
	decl *regexp.Regexp
	file string
}

func providerPlacements(name string) []placement {
	return []placement{
		{regexp.MustCompile(`(?m)^func New\(`), name + ".go"},
		{regexp.MustCompile(`(?m)^func \(\*Provider\) Info\(\)`), name + ".go"},
		{regexp.MustCompile(`(?m)^var coverage\b`), "coverage.go"},
	}
}

var fileProviderPlacements = []placement{
	{regexp.MustCompile(`(?m)^type checkpoint struct`), "cursor.go"},
	{regexp.MustCompile(`(?m)^func \([^)]*\) Start\((\w+ )?model\.SourceRef\) \(\*checkpoint, error\)`), "parse.go"},
	{regexp.MustCompile(`(?m)^var Catalog\b`), "record.go"},
}

func providerContractProblems(name string, src providerSources) []string {
	var problems []string
	placements := providerPlacements(name)
	code := strings.Join(slices.Collect(maps.Values(src.files)), "\n")
	if strings.Contains(code, "filesource.Layout") {
		if !strings.Contains(src.tests, "providertest.Suite{") {
			problems = append(problems, fmt.Sprintf("internal/provider/%s is a file provider but never runs providertest.Suite", name))
		}
		placements = append(placements, fileProviderPlacements...)
	}
	for _, p := range placements {
		var found []string
		for file, content := range src.files {
			if p.decl.MatchString(content) {
				found = append(found, file)
			}
		}
		slices.Sort(found)
		if len(found) != 1 || found[0] != p.file {
			problems = append(problems, fmt.Sprintf("internal/provider/%s: %s must be declared once, in %s; found in %v", name, p.decl, p.file, found))
		}
	}
	return problems
}

func TestProviderPackagesRunTheSuiteAndPlaceDeclarations(t *testing.T) {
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
		src := providerSources{files: map[string]string{}}
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(f, "_test.go") {
				src.tests += string(data)
			} else {
				src.files[filepath.Base(f)] = string(data)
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

func TestProviderContractCheckerFlagsMissingSuitesAndMisplacedDeclarations(t *testing.T) {
	good := map[string]string{
		"x.go":        "type Provider struct{ filesource.Layout }\nfunc New(home string) *Provider\nfunc (*Provider) Info() provider.Info",
		"coverage.go": "var coverage = provider.Fields{}",
		"cursor.go":   "type checkpoint struct {",
		"parse.go":    "func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {",
		"record.go":   "var Catalog = linefile.Catalog{}",
	}
	suite := "providertest.Suite{New: f, Contract: cs}.Run(t)"
	if got := providerContractProblems("x", providerSources{files: good, tests: suite}); len(got) != 0 {
		t.Fatalf("conforming provider: %v", got)
	}
	if got := providerContractProblems("x", providerSources{files: good, tests: "providertest.RunFile(t, f, cs)"}); len(got) != 1 {
		t.Fatalf("missing suite: %v", got)
	}
	moved := maps.Clone(good)
	moved["catalog.go"], moved["record.go"] = moved["record.go"], ""
	if got := providerContractProblems("x", providerSources{files: moved, tests: suite}); len(got) != 1 || !strings.Contains(got[0], "catalog.go") {
		t.Fatalf("misplaced catalog: %v", got)
	}
	db := map[string]string{"x.go": "func New(home string, db *sql.DB) *Provider\nfunc (*Provider) Info() provider.Info", "coverage.go": "var coverage = provider.Fields{}"}
	if got := providerContractProblems("x", providerSources{files: db}); len(got) != 0 {
		t.Fatalf("database provider: %v", got)
	}
}
