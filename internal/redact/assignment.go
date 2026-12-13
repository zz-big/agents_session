package redact

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	assignmentKey  = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])([A-Za-z][A-Za-z0-9_.-]*)["']?[ \t]*(?::=|=|:)[ \t]*`)
	referenceValue = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)
)

func assignmentMatches(s string) []Match {
	var matches []Match
	quoted := quotedAssignments(s)
	quoteIndex := 0
	for _, loc := range assignmentKey.FindAllStringSubmatchIndex(s, -1) {
		key := s[loc[2]:loc[3]]
		credential, tokenOnly := secretKey(key)
		if !credential {
			continue
		}
		start := loc[1]
		if start == len(s) {
			continue
		}
		sep := strings.Trim(s[loc[3]:loc[1]], "\"' \t")
		for quoteIndex < len(quoted) && quoted[quoteIndex].end <= loc[2] {
			quoteIndex++
		}
		var outer *quotedAssignment
		if quoteIndex < len(quoted) && quoted[quoteIndex].start < loc[2] {
			outer = &quoted[quoteIndex]
		}
		ctx := contextOf(s, loc[2], key, sep, outer)
		if ctx.argumentQuote() == 0 && (s[start] == '"' || s[start] == '\'') {
			end, ok := quotedValueEnd(s, start)
			if !ok {
				continue
			}
			value := s[start+1 : end-1]
			if strings.ContainsAny(value[:1], "$<{") || pathLike(value) || tokenOnly && (len(value) < 8 || digitsOnly(value)) {
				continue
			}
			matches = append(matches, Match{Start: start, End: end, Type: "assignment"})
			continue
		}
		end := bareValueEnd(s, start, ctx)
		value := s[start:end]
		ambiguous := referenceValue.MatchString(value) && !ctx.data(s, value, end)
		if len(value) < 8 || ambiguous || pathLike(value) || strings.ContainsAny(value[:1], "$<{") || tokenOnly && digitsOnly(value) {
			continue
		}
		switch ctx {
		case queryContext, singleArgContext, doubleArgContext, singleCommandContext, doubleCommandContext, yamlContext:
		default:
			after := end
			for after < len(s) && (s[after] == ' ' || s[after] == '\t') {
				after++
			}
			if after < len(s) && (s[after] == '(' || s[after] == '[') {
				continue
			}
		}

		matches = append(matches, Match{Start: start, End: end, Type: "assignment"})
	}
	return matches
}

func secretKey(key string) (credential, tokenOnly bool) {
	parts := components(key)
	switch parts[len(parts)-1] {
	case "file", "path", "dir", "source", "type", "name", "mode", "env", "id", "url", "count", "limit", "enabled", "disabled":
		return false, false
	}
	for i, p := range parts {
		switch p {
		case "password", "passwd", "secret", "apikey", "credential", "credentials":
			return true, false
		case "key":
			if i > 0 && (parts[i-1] == "api" || parts[i-1] == "access" || parts[i-1] == "private" || parts[i-1] == "signing") {
				return true, false
			}
		case "token":
			credential = true
		}
	}
	return credential, credential && len(parts) > 1
}
func components(key string) []string {
	var parts []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			parts = append(parts, strings.ToLower(b.String()))
			b.Reset()
		}
	}
	runes := []rune(key)
	for i, r := range runes {
		switch {
		case r == '_' || r == '-' || r == '.':
			flush()
			continue
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) ||
			(unicode.IsUpper(runes[i-1]) && i+1 < len(runes) && unicode.IsLower(runes[i+1]))):
			flush()
		}
		b.WriteRune(r)
	}
	flush()
	return parts
}

func pathLike(s string) bool {
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../")
}
func digitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
