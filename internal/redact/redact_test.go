package redact

import (
	"strings"
	"testing"
)

func TestRulesAndNegatives(t *testing.T) {
	for _, tc := range []struct{ kind, text string }{
		{"api_key", "sk-" + strings.Repeat("a", 25)},
		{"api_key", "ghp_" + strings.Repeat("b", 25)},
		{"private_key", "-----BEGIN PRIVATE KEY-----\nfake material\n-----END PRIVATE KEY-----"},
		{"jwt", "eyJhbGciOiJub25lIn0.eyJzdWIiOiJleGFtcGxlIn0.fakeSignature"},
		{"url_credentials", "https://user:made-up-password@example.com/path"},
		{"assignment", `password="made-up-value"`},
		{"assignment", "token=example-secret-value"},
	} {
		got, m := Apply(tc.text)
		if len(m) != 1 || m[0].Type != tc.kind || !strings.Contains(got, "[redacted:"+tc.kind+"]") {
			t.Fatalf("%s: %s %+v", tc.kind, got, m)
		}
	}
	for _, text := range []string{"token=getToken()", "password=longIdentifier", `password=""`, "/work/team/project", "abcdef0123456789abcdef0123456789", "sk-short", "https://example.com/path", "token = ${TOKEN}"} {
		got, m := Apply(text)
		if got != text || len(m) != 0 {
			t.Fatalf("false positive %q", text)
		}
	}
}
func TestOverlapUsesOriginalText(t *testing.T) {
	text := `secret="sk-` + strings.Repeat("a", 25) + `"`
	got, m := Apply(text)
	if got != "secret=[redacted:assignment]" || len(m) != 1 || m[0].Type != "assignment" {
		t.Fatalf("%s %+v", got, m)
	}
	block := "-----BEGIN PRIVATE KEY-----\ntoken=example-secret-value\n-----END PRIVATE KEY-----"
	got, m = Apply(block)
	if got != "[redacted:private_key]" || len(m) != 1 {
		t.Fatal("nested matches")
	}
}
