package all

import "testing"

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
