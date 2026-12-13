package textindex

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

type run struct {
	cjk  bool
	text []rune
}

func runs(s string) []run {
	var out []run
	var cur []rune
	cjk := false
	flush := func() {
		if len(cur) > 0 {
			out = append(out, run{cjk, cur})
			cur = nil
		}
	}
	for _, r := range strings.ToLower(s) {
		switch {
		case isCJK(r):
			if !cjk {
				flush()
			}
			cjk = true
			cur = append(cur, r)
		case isWord(r):
			if cjk {
				flush()
			}
			cjk = false
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

func bigrams(r []rune) []string {
	var out []string
	for i := 0; i+1 < len(r); i++ {
		out = append(out, string(r[i:i+2]))
	}
	return out
}

func Tokens(text string) []string {
	var out []string
	for _, r := range runs(text) {
		if r.cjk {
			out = append(out, bigrams(r.text)...)
			out = append(out, string(r.text[len(r.text)-1]))
		} else {
			out = append(out, string(r.text))
		}
	}
	return out
}

func Index(text string) string { return strings.Join(Tokens(text), " ") }

type Group struct {
	Tokens []string
	Prefix bool
}

func Query(text string) []Group {
	var out []Group
	for _, r := range runs(text) {
		switch {
		case r.cjk && len(r.text) == 1:
			out = append(out, Group{Tokens: []string{string(r.text)}, Prefix: true})
		case r.cjk:
			out = append(out, Group{Tokens: bigrams(r.text)})
		default:
			out = append(out, Group{Tokens: []string{string(r.text)}, Prefix: len(r.text) > 1})
		}
	}
	return out
}

func Match(tokens []string, groups []Group) bool {
	if len(groups) == 0 {
		return false
	}
	for _, g := range groups {
		if !matchGroup(tokens, g) {
			return false
		}
	}
	return true
}

func matchGroup(tokens []string, g Group) bool {
	if g.Prefix {
		for _, t := range tokens {
			if strings.HasPrefix(t, g.Tokens[0]) {
				return true
			}
		}
		return false
	}
	for i := 0; i+len(g.Tokens) <= len(tokens); i++ {
		ok := true
		for j, q := range g.Tokens {
			if tokens[i+j] != q {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func Snippet(text string, groups []Group, width int) string {
	lower := strings.ToLower(text)
	at := -1
	for _, g := range groups {
		needle := strings.Join(g.Tokens, "")
		if !g.Prefix && len(g.Tokens) > 1 {
			var b strings.Builder
			b.WriteString(g.Tokens[0])
			for _, t := range g.Tokens[1:] {
				_, n := utf8.DecodeRuneInString(t)
				b.WriteString(t[n:])
			}
			needle = b.String()
		}
		if i := strings.Index(lower, needle); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	first := 0
	if at > 0 {
		first = utf8.RuneCountInString(lower[:at])
	}
	first = max(0, first-width/3)
	start := runeOffset(text, 0, first)
	end := runeOffset(text, start, width)
	out := strings.ToValidUTF8(text[start:end], "\uFFFD")
	if start > 0 {
		out = "..." + out
	}
	if end < len(text) {
		out += "..."
	}
	return out
}

func runeOffset(s string, from, n int) int {
	i := from
	for ; n > 0 && i < len(s); n-- {
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
	}
	return i
}
