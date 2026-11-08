package textindex

import (
	"reflect"
	"strings"
	"testing"
)

// Chinese test text is written as escapes: code must not contain CJK text.
const (
	ceShi   = "\u6d4b\u8bd5"             // "test"
	jieKou  = "\u63a5\u53e3"             // "interface"
	ceShiJK = ceShi + jieKou             // a four-character run
	shi     = "\u8bd5"                   // second character of ceShi
	other   = "\u6587\u6863\u89c4\u8303" // unrelated four characters
)

func TestTokens(t *testing.T) {
	got := Tokens("Fix " + ceShiJK + ", v2!")
	want := []string{"fix", "\u6d4b\u8bd5", "\u8bd5\u63a5", "\u63a5\u53e3", "\u53e3", "v2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Tokens = %q, want %q", got, want)
	}
}

func TestMatch(t *testing.T) {
	doc := Tokens("Please " + ceShiJK + " in Capture engine")
	cases := []struct {
		query string
		want  bool
	}{
		{ceShi, true},            // two-character word
		{jieKou, true},           // word at the end of a run
		{ceShiJK, true},          // phrase
		{shi, true},              // single character in the middle
		{"\u53e3", true},         // single character at the end
		{other, false},           // absent
		{jieKou + ceShi, false},  // characters present but out of order
		{"cap", true},            // word prefix
		{"CAPTURE engine", true}, // case-insensitive, AND of words
		{"capture missing", false},
		{"", false},
		{"  ,.", false},
	}
	for _, c := range cases {
		if got := Match(doc, Query(c.query)); got != c.want {
			t.Errorf("Match(%q) = %v, want %v", c.query, got, c.want)
		}
	}
}

func TestSnippetUsesOriginalText(t *testing.T) {
	text := strings.Repeat("a ", 50) + "Found " + ceShiJK + " here" + strings.Repeat(" b", 50)
	s := Snippet(text, Query(jieKou), 20)
	if !strings.Contains(s, jieKou) || !strings.HasPrefix(s, "...") || !strings.HasSuffix(s, "...") {
		t.Fatalf("snippet %q", s)
	}
	if s := Snippet("Capture Engine", Query("engine"), 40); s != "Capture Engine" {
		t.Fatalf("snippet keeps original case: %q", s)
	}
}
