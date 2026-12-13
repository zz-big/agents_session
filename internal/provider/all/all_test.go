package all

import (
	"os"
	"strings"
	"testing"

	"asx/internal/provider"
)

func TestProvidersHaveDistinctAgentsDisplayNamesAndParserVersions(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Providers("/Users/me") {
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

func TestRegisteredCoverageDeclaresEveryFieldAndDocumentsMissingOnes(t *testing.T) {
	data, err := os.ReadFile("../../../docs/provider.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	for _, p := range Providers("/Users/me") {
		info := p.Info()
		start := strings.Index(doc, "\n## "+info.DisplayName+"\n")
		if start < 0 {
			t.Errorf("docs/provider.md has no section %q", info.DisplayName)
			continue
		}
		section := doc[start+1:]
		if end := strings.Index(section[3:], "\n## "); end >= 0 {
			section = section[:end+3]
		}
		for _, f := range provider.Fields {
			s, ok := info.Coverage[f]
			if !ok {
				t.Errorf("%s does not declare %s", info.Agent, f)
			}
			if s == provider.Missing && !strings.Contains(section, "`"+string(f)+"`") {
				t.Errorf("%s declares %s missing, but its docs/provider.md section does not explain it", info.Agent, f)
			}
		}
	}
}
