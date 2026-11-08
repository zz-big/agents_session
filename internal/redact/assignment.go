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
	// member paths without digits (password=options.password).
	referenceValue = regexp.MustCompile(`^[A-Za-z_]+(?:\.[A-Za-z_]+)*$`)
)

// assignmentMatches owns the value grammar; Apply only resolves overlaps and
// replaces original byte spans. Complete single-line quoted literals support
// backslash escapes. Unfinished/multiline literals remain available to strong
// independent rules, such as private-key blocks; do not hide just their prefix.
func assignmentMatches(s string) []Match {
	var matches []Match
	for _, loc := range assignmentKey.FindAllStringSubmatchIndex(s, -1) {
		credential, tokenOnly := secretKey(s[loc[2]:loc[3]])
		if !credential {
			continue
		}
		start := loc[1]
		if start == len(s) {
			continue
		}
		if s[start] == '"' || s[start] == '\'' {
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
		end := start
		for end < len(s) && bareValueByte(s[end]) {
			end++
		}
		value := s[start:end]
		if len(value) < 8 || referenceValue.MatchString(value) || pathLike(value) || tokenOnly && digitsOnly(value) {
			continue
		}
		// A bare prefix of a call or indexing expression is not a literal.
		after := end
		for after < len(s) && (s[after] == ' ' || s[after] == '\t') {
			after++
		}
		if after < len(s) && (s[after] == '(' || s[after] == '[') {
			continue
		}
		matches = append(matches, Match{Start: start, End: end, Type: "assignment"})
	}
	return matches
}

// secretKey reports whether a key names a credential, by its components
// (split at _, -, . and lower-to-upper case changes): GITHUB_TOKEN,
// db_password, AWS_SECRET_ACCESS_KEY, apiKey, config.token. tokenOnly is set
// for compound keys matched only through "token" (token_count, id_token),
// whose numeric or short values are usually counts, not credentials.
func secretKey(key string) (credential, tokenOnly bool) {
	parts := components(key)
	// A key that names where or how a credential is kept (API_KEY_FILE,
	// credentialSource, token_type) holds metadata, not the credential.
	switch parts[len(parts)-1] {
	case "file", "path", "dir", "source", "type", "name", "mode", "env", "id", "url", "count", "limit":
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
		case unicode.IsUpper(r) && i > 0 && unicode.IsLower(runes[i-1]):
			flush()
		}
		b.WriteRune(r)
	}
	flush()
	return parts
}
// pathLike values are file locations, never the credential itself.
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
func quotedValueEnd(s string, start int) (int, bool) {
	quote := s[start]
	for i := start + 1; i < len(s); i++ {
		switch s[i] {
		case '\r', '\n':
			return 0, false
		case '\\':
			if i+1 < len(s) && s[i+1] != '\r' && s[i+1] != '\n' {
				i++
			}
		case quote:
			return i + 1, i > start+1
		}
	}
	return 0, false
}
func bareValueByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '+' || b == '.' || b == '/' || b == '=' || b == '-'
}
