package redact

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	// assignmentKey finds `key=`, `key:` and `key :=` with an optional closing
	// quote after the key, as in env files, shell, YAML, JSON and code. Whether
	// the key names a credential is decided by secretKey, not by the pattern.
	// A key may contain "-" (x-api-key) but may also follow one (--token=).
	assignmentKey = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])([A-Za-z][A-Za-z0-9_.-]*)["']?[ \t]*(?::=|=|:)[ \t]*`)
	// referenceValue is a bare value that reads as code: identifiers and
	// member paths, including digits after the first character. A bare value
	// with this shape needs explicit literal context to be treated as a secret.
	referenceValue = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)
)

// assignmentMatches owns the value grammar; Apply only resolves overlaps and
// replaces original byte spans. Complete single-line quoted literals support
// backslash escapes. Unfinished/multiline literals remain available to strong
// independent rules, such as private-key blocks; do not hide just their prefix.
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
		// Only token-run contexts may have stopped inside a code expression.
		// Complete query/argument/YAML spans must not inspect unrelated text.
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

// secretKey reports whether a key names a credential, by its components
// (split at separators, camel-case and acronym boundaries): GITHUB_TOKEN,
// db_password, AWS_SECRET_ACCESS_KEY, apiKey, config.token. tokenOnly is set
// for compound keys matched only through "token" (access_token, id_token),
// whose numeric or short values are usually counts, not credentials.
func secretKey(key string) (credential, tokenOnly bool) {
	parts := components(key)
	// A key that names where or how a credential is kept (API_KEY_FILE,
	// credentialSource, token_type) holds metadata, not the credential.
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

// pathLike values are excluded by this heuristic as credential locations.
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
