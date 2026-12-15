package all

import (
	"slices"
	"strings"
	"testing"

	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func TestProblemsNameEverythingThatMakesAnAgentUnverified(t *testing.T) {
	verified := provider.Info{Agent: "toy", Verified: "1.10.0"}
	census := func(change func(*linefile.Census)) *linefile.Census {
		c := linefile.NewCensus()
		c.Sources, c.Versions["1.9.3"], c.Versions["1.10.0-alpha.2"], c.Gaps["known"] = 1, 1, 1, 5
		change(c)
		return c
	}
	for _, tc := range []struct {
		name string
		info provider.Info
		c    *linefile.Census
		want []string
	}{
		{"older versions and gaps pass", verified, census(func(*linefile.Census) {}), nil},
		{"unknown kinds", verified, census(func(c *linefile.Census) { c.Unknown["b"], c.Unknown["a"] = 1, 2 }), []string{"a (2)", "b (1)"}},
		{"undecodable records", verified, census(func(c *linefile.Census) { c.Undecodable = 3 }), []string{"3 records"}},
		{"newer version", verified, census(func(c *linefile.Census) { c.Versions["1.10.1-alpha.1"] = 1 }), []string{"1.10.1-alpha.1 is newer"}},
		{"version field gone", verified, census(func(c *linefile.Census) { clear(c.Versions) }), []string{"no version found"}},
		{"format without versions", provider.Info{Agent: "toy"}, census(func(c *linefile.Census) { clear(c.Versions) }), nil},
		{"sources gone", verified, linefile.NewCensus(), []string{"no session source"}},
	} {
		got := problems(tc.info, tc.c)
		if !slices.EqualFunc(got, tc.want, strings.Contains) {
			t.Errorf("%s: problems %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestVersionsOrderPreReleasesBeforeTheirRelease(t *testing.T) {
	ordered := []string{"0.0.0-converter", "0.9.2", "0.10.0-alpha.2", "0.10.0-alpha.10", "0.10.0-alpha.10.1", "0.10.0-rc.1", "0.10.0", "0.10.1", "1.5", "4"}
	for i := range ordered {
		for j := range ordered {
			if got, want := CompareVersions(ordered[i], ordered[j]), min(1, max(-1, i-j)); got != want {
				t.Errorf("compare %s with %s = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}
}

func TestVerifiedVersionsAreStatedInTheAgentDoc(t *testing.T) {
	for _, p := range Providers(Deps{Home: "/Users/me"}) {
		info := p.Info()
		if doc, ok := agentDoc(t, info.Agent); ok && info.Verified != "" && !strings.Contains(doc, "`"+info.Verified+"`") {
			t.Errorf("docs/agents/%s.md does not state the verified version `%s`", info.Agent, info.Verified)
		}
	}
}
