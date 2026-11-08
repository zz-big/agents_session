// Package redact finds high-confidence credential forms in stored text.
// Offsets are byte positions in the original input; matched values are never
// retained in the result. This is a heuristic, not a secret detector.
package redact

import (
	"regexp"
	"sort"
	"strings"
)

type Match struct {
	Start, End int
	Type       string
}
type rule struct {
	kind    string
	pattern *regexp.Regexp
	group   int
}

var rules = []rule{
	{"private_key", regexp.MustCompile(`(?s)-----BEGIN (?:[A-Z]+ )?PRIVATE KEY-----.*?-----END (?:[A-Z]+ )?PRIVATE KEY-----`), 0},
	{"api_key", regexp.MustCompile(`\b(?:sk-(?:proj-|ant-api[0-9]+-)?[A-Za-z0-9_-]{20,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|xox[baprs]-[A-Za-z0-9-]{20,}|AKIA[A-Z0-9]{16}|AIza[0-9A-Za-z_-]{35}|[sr]k_live_[0-9A-Za-z]{16,})\b`), 0},
	{"bearer", regexp.MustCompile(`(?i)\bbearer[ \t]+([A-Za-z0-9._~+/-]{16,}=*)`), 1},
	{"jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b`), 0},
	{"url_credentials", regexp.MustCompile(`(?i)https?://([^\s/@]+:[^\s/@]+)@`), 1},
}

// Apply resolves overlaps by earliest start, longest match, then rule order.
func Apply(s string) (string, []Match) {
	type candidate struct {
		Match
		order int
	}
	var all []candidate
	for order, rule := range rules {
		for _, loc := range rule.pattern.FindAllStringSubmatchIndex(s, -1) {
			start, end := loc[2*rule.group], loc[2*rule.group+1]
			all = append(all, candidate{Match{start, end, rule.kind}, order})
		}
	}
	for _, match := range assignmentMatches(s) {
		all = append(all, candidate{Match: match, order: len(rules)})
	}

	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End != b.End {
			return a.End > b.End
		}
		return a.order < b.order
	})
	var out strings.Builder
	var matches []Match
	at := 0
	for _, c := range all {
		if c.Start < at {
			continue
		}
		out.WriteString(s[at:c.Start])
		out.WriteString("[redacted:" + c.Type + "]")
		at = c.End
		matches = append(matches, c.Match)
	}
	if len(matches) == 0 {
		return s, nil
	}
	out.WriteString(s[at:])
	return out.String(), matches
}
