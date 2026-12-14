package all

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func TestSkillFoldersAreCleanPathsInsideTheAgentHome(t *testing.T) {
	for _, p := range Providers(Deps{Home: "/Users/me"}) {
		dir := p.Info().SkillDir
		if dir == "" {
			continue
		}
		if !filepath.IsLocal(dir) || filepath.Clean(dir) != dir {
			t.Errorf("agent %q declares skill folder %q, want a clean path inside the home", p.Info().Agent, dir)
		}
	}
}

func TestProvidersHaveDistinctAgentsDisplayNamesAndParserVersions(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Providers(Deps{Home: "/Users/me"}) {
		info := p.Info()
		if info.Agent == "" {
			t.Fatalf("provider %T has no agent", p)
		}
		if seen[string(info.Agent)] {
			t.Errorf("agent %q is registered twice", info.Agent)
		}
		seen[string(info.Agent)] = true
		if info.DisplayName == "" {
			t.Errorf("agent %q has no display name", info.Agent)
		}
		if info.ParserVersion < 1 {
			t.Errorf("agent %q has parser version %d, want at least 1", info.Agent, info.ParserVersion)
		}
	}
}

func agentSection(t *testing.T, name string) (string, bool) {
	t.Helper()
	data, err := os.ReadFile("../../../docs/provider.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	start := strings.Index(doc, "\n## "+name+"\n")
	if start < 0 {
		t.Errorf("docs/provider.md has no section %q", name)
		return "", false
	}
	section := doc[start+1:]
	if end := strings.Index(section[3:], "\n## "); end >= 0 {
		section = section[:end+3]
	}
	return section, true
}

func TestCatalogIgnoredKindsAreExplainedInTheAgentSection(t *testing.T) {
	for _, p := range Providers(Deps{Home: "/Users/me"}) {
		c, ok := p.(linefile.Cataloged)
		if !ok {
			continue
		}
		name := p.Info().DisplayName
		section, ok := agentSection(t, name)
		if !ok {
			continue
		}
		for _, catalog := range c.Catalogs() {
			for kind, role := range catalog.Roles {
				if role == linefile.Ignored && !strings.Contains(section, "`"+kind+"`") {
					t.Errorf("%s ignores %q, but its docs/provider.md section does not name it", name, kind)
				}
			}
		}
	}
}

var supportName = map[provider.Support]string{provider.Absent: "absent", provider.Missing: "missing"}

var supportMark = map[provider.Support]string{provider.Captured: "✓", provider.Absent: "—", provider.Missing: "○"}

func coverageMatrix(ps []provider.Provider) string {
	var b strings.Builder
	b.WriteString("| |")
	for _, p := range ps {
		b.WriteString(" " + p.Info().DisplayName + " |")
	}
	b.WriteString("\n|---|")
	for range ps {
		b.WriteString("---|")
	}
	b.WriteString("\n")
	for _, f := range provider.Fields {
		b.WriteString("| `" + string(f) + "` |")
		for _, p := range ps {
			b.WriteString(" " + supportMark[p.Info().Coverage[f]] + " |")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestProviderDocCoverageMatrixMatchesDeclaredCoverage(t *testing.T) {
	data, err := os.ReadFile("../../../docs/provider.md")
	if err != nil {
		t.Fatal(err)
	}
	want := coverageMatrix(Providers(Deps{Home: "/Users/me"}))
	if !strings.Contains(string(data), want) {
		t.Errorf("docs/provider.md coverage matrix is out of date; replace it with:\n%s", want)
	}
}

func TestRegisteredCoverageDeclaresEveryFieldAndDocumentsUncapturedOnes(t *testing.T) {
	for _, p := range Providers(Deps{Home: "/Users/me"}) {
		info := p.Info()
		section, ok := agentSection(t, info.DisplayName)
		if !ok {
			continue
		}
		for _, f := range provider.Fields {
			s, ok := info.Coverage[f]
			if !ok {
				t.Errorf("%s does not declare %s", info.Agent, f)
			}
			if (s == provider.Missing || s == provider.Absent) && !strings.Contains(section, "`"+string(f)+"`") {
				t.Errorf("%s declares %s %s, but its docs/provider.md section does not explain it", info.Agent, f, supportName[s])
			}
		}
	}
}

func TestProvidersOfferBothCatalogMethodsOrNeither(t *testing.T) {
	for _, p := range registered(Deps{Home: "/Users/me"}) {
		_, list := p.(interface{ Catalogs() []linefile.Catalog })
		_, per := p.(interface {
			CatalogFor(model.SourceRef) (linefile.Catalog, linefile.Decoder, bool)
		})
		if list != per {
			t.Errorf("%s implements only one of Catalogs and CatalogFor", p.Info().Agent)
		}
	}
}
