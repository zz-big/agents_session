// Package textindex is the one tokenizer for search, shared by every store so
// local and server search give the same results without database-specific
// language extensions. It depends on nothing in this module.
//
// Text is lowercased and split into runs. A CJK run becomes its overlapping
// two-character tokens plus its last character alone, so two-character words
// and single characters are both findable. Other letters and digits form
// word tokens. Everything else separates tokens.
//
// Query semantics: every query group must match (AND). A CJK group matches its
// tokens as a consecutive phrase; a single CJK character matches any token
// starting with it. A word group matches any token it is a prefix of.
package textindex

import (
	"strings"
	"unicode"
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

// Tokens returns the index tokens of text, in order.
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

// Index returns the tokens of text joined by spaces, ready for storage.
func Index(text string) string { return strings.Join(Tokens(text), " ") }

// Group is one AND-ed part of a query.
type Group struct {
	Tokens []string // a CJK phrase, or a single word
	Prefix bool     // match tokens starting with the single token
}

// Query parses query text; no groups means nothing to search for.
func Query(text string) []Group {
	var out []Group
	for _, r := range runs(text) {
		switch {
		case r.cjk && len(r.text) == 1:
			out = append(out, Group{Tokens: []string{string(r.text)}, Prefix: true})
		case r.cjk:
			out = append(out, Group{Tokens: bigrams(r.text)})
		default:
			out = append(out, Group{Tokens: []string{string(r.text)}, Prefix: true})
		}
	}
	return out
}

// Match reports whether tokens (from Tokens) satisfy every group. It is the
// reference semantics that database-backed stores must reproduce.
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

// Snippet returns up to width runes of text around the first occurrence of a
// query group, from the original text rather than the tokens.
func Snippet(text string, groups []Group, width int) string {
	lower := []rune(strings.ToLower(text))
	orig := []rune(text)
	at := -1
	for _, g := range groups {
		needle := []rune(strings.Join(g.Tokens, ""))
		if !g.Prefix && len(g.Tokens) > 1 {
			// Rebuild the phrase from overlapping bigrams.
			needle = []rune(g.Tokens[0])
			for _, t := range g.Tokens[1:] {
				needle = append(needle, []rune(t)[1])
			}
		}
		if i := indexRunes(lower, needle); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at < 0 {
		at = 0
	}
	start := max(0, at-width/3)
	end := min(len(orig), start+width)
	s := string(orig[start:end])
	if start > 0 {
		s = "..." + s
	}
	if end < len(orig) {
		s += "..."
	}
	return s
}

func indexRunes(s, sub []rune) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if string(s[i:i+len(sub)]) == string(sub) {
			return i
		}
	}
	return -1
}
