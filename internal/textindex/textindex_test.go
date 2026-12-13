package textindex

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	ceShi   = "\u6d4b\u8bd5"
	jieKou  = "\u63a5\u53e3"
	ceShiJK = ceShi + jieKou
	shi     = "\u8bd5"
	other   = "\u6587\u6863\u89c4\u8303"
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
		{ceShi, true},
		{jieKou, true},
		{ceShiJK, true},
		{shi, true},
		{"\u53e3", true},
		{other, false},
		{jieKou + ceShi, false},
		{"cap", true},
		{"CAPTURE engine", true},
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

func TestOneCharacterWordIsExact(t *testing.T) {
	doc := Tokens("a apple x2")
	if !Match(doc, Query("a")) || !Match(Tokens("apple"), Query("ap")) {
		t.Fatal("exact and two-character prefix must match")
	}
	if Match(Tokens("apple"), Query("a")) || Match(doc, Query("x")) {
		t.Fatal("a one-character word matched as a prefix")
	}
	if g := Query("a"); g[0].Prefix {
		t.Fatalf("Query(a) = %+v, want an exact group", g)
	}
}

func TestSnippetAlignsAfterCaseMapping(t *testing.T) {
	text := strings.Repeat("\u0130", 300) + " needle tail"
	if s := Snippet(text, Query("needle"), 30); !strings.Contains(s, "needle tail") {
		t.Fatalf("snippet %q", s)
	}
	if s := Snippet("ok \xff needle", Query("needle"), 30); !strings.Contains(s, "needle") || !utf8.ValidString(s) {
		t.Fatalf("snippet over invalid UTF-8 %q", s)
	}
}

func BenchmarkSnippetLarge(b *testing.B) {
	text := strings.Repeat("lorem ipsum dolor ", 300000) + " needle"
	g := Query("needle")
	for b.Loop() {
		Snippet(text, g, 120)
	}
}
