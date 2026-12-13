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
)

func TestTokens(t *testing.T) {
	got := tokens("Fix " + ceShiJK + ", v2!")
	want := []string{"fix", "\u6d4b\u8bd5", "\u8bd5\u63a5", "\u63a5\u53e3", "\u53e3", "v2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokens = %q, want %q", got, want)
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
