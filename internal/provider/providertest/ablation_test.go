package providertest

import (
	"strconv"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider/linefile"
	"asx/internal/store/storetest"
)

func TestAblationFlagsHandledKindsThatChangeNothingAndIgnoredKindsThatMatter(t *testing.T) {
	check := single(linefile.Catalog{
		Kind: func(line []byte) (string, bool) {
			s := strings.TrimSpace(string(line))
			return s, s != "" && s != "{}"
		},
		Roles: map[string]linefile.Role{"used": linefile.Handled, "dead": linefile.Handled, "noise": linefile.Ignored, "leaky": linefile.Ignored},
	}, func(string) bool { return true })
	parse := func(c FileCase) storetest.Snapshot {
		var s storetest.Snapshot
		for n, line := range strings.Split(c.Files["s.log"], "\n") {
			switch strings.TrimSpace(line) {
			case "used", "leaky":
				s.Diagnostics = append(s.Diagnostics, model.Diagnostic{Key: line, Code: model.DiagnosticBadAttachment})
			case "{}":
				s.Diagnostics = append(s.Diagnostics, model.Diagnostic{Source: model.SourceRef{Path: "s.log"}, Key: offsetOf(c.Files["s.log"], n), Code: model.DiagnosticBadRecord})
			}
		}
		return s
	}
	cases := []FileCase{{Name: "one", Files: map[string]string{"s.log": "used\ndead\nnoise\nleaky\n"}}}
	got := ablationProblems(cases, []storetest.Snapshot{parse(cases[0])}, check, parse)
	if len(got) != 2 || !strings.Contains(got[0], `handled kind "dead"`) || !strings.Contains(got[1], `ignored kind "leaky"`) {
		t.Fatalf("problems %q", got)
	}
}

func offsetOf(content string, line int) string {
	offset := 0
	for i, l := range strings.SplitAfter(content, "\n") {
		if i == line {
			break
		}
		offset += len(l)
	}
	return strconv.Itoa(offset)
}

func single(c linefile.Catalog, applies func(rel string) bool) catalogs {
	return catalogs{all: []linefile.Catalog{c}, of: func(rel string) (linefile.Catalog, bool) { return c, applies(rel) }}
}
