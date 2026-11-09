package redact

import "strings"

// bareValueEnd extracts the original value span in its recognized context.
// Classification and replacement must see the complete value, not the prefix
// that happens to fit the code-token alphabet. Context classification belongs
// to context.go; the scanner does not infer command semantics from a key name.
func bareValueEnd(s string, start int, c context) int {
	switch c {
	case queryContext:
		end := start
		for end < len(s) && !strings.ContainsRune("&#\"'<> \t\r\n", rune(s[end])) {
			end++
		}
		return end
	case singleArgContext, doubleArgContext, singleCommandContext, doubleCommandContext:
		return argumentValueEnd(s, start, c.argumentQuote(), c == singleCommandContext || c == doubleCommandContext)
	case yamlContext:
		return yamlValueEnd(s, start)
	}
	end := start
	for end < len(s) && bareValueByte(s[end]) {
		end++
	}
	return end
}

// argumentValueEnd keeps percent escapes and escaped quotes inside the value.
// A field argument ("token=v") is one opaque string: without a declared
// format, ampersands and hashes inside it cannot be assumed to delimit fields
// or fragments. An env assignment inside a quoted command ("TOKEN=v make
// test") ends at the first unescaped blank, so the rest of the command stays
// readable. Require a closing quote before accepting a candidate.
func argumentValueEnd(s string, start int, quote byte, word bool) int {
	close, ok := quotedTailEnd(s, start, quote)
	if !ok {
		return start
	}
	if !word {
		return close - 1
	}
	for i := start; i < close-1; i++ {
		switch s[i] {
		case '\\':
			i++
		case ' ', '\t':
			return i
		}
	}
	return close - 1
}

// yamlValueEnd handles a standalone plain mapping scalar. An adjacent # is
// data; only a whitespace-separated # begins a comment. Flow/code delimiters
// reject this candidate rather than exposing a partly replaced expression.
func yamlValueEnd(s string, start int) int {
	end := start
	for end < len(s) {
		b := s[end]
		if b == '\r' || b == '\n' {
			break
		}
		if b == '#' && (end == start || s[end-1] == ' ' || s[end-1] == '\t') {
			break
		}
		if b == '=' && end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
			return start
		}
		if strings.ContainsRune(",[]{}()\"'|", rune(b)) {
			return start
		}
		end++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return end
}

// lineEndsAfter recognizes YAML trailing space or a separated comment. A #
// immediately following a scalar must have been consumed as part of its value.
func lineEndsAfter(s string, at int) bool {
	rest := s[at:]
	if i := strings.IndexAny(rest, "\r\n"); i >= 0 {
		rest = rest[:i]
	}
	tail := strings.TrimLeft(rest, " \t")
	return tail == "" || len(tail) < len(rest) && strings.HasPrefix(tail, "#")
}

func quotedValueEnd(s string, start int) (int, bool) {
	end, ok := quotedTailEnd(s, start+1, s[start])
	return end, ok && end > start+2
}
func quotedTailEnd(s string, start int, quote byte) (int, bool) {
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '\r', '\n':
			return 0, false
		case '\\':
			if i+1 < len(s) && s[i+1] != '\r' && s[i+1] != '\n' {
				i++
			}
		case quote:
			return i + 1, true
		}
	}
	return 0, false
}
func bareValueByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '+' || b == '.' || b == '/' || b == '=' || b == '-'
}
