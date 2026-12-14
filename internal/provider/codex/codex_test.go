package codex_test

import (
	"os"

	"strings"
	"testing"

	"asx/internal/provider"
	"asx/internal/provider/codex"
	"asx/internal/provider/providertest"
)

func cases(t testing.TB) []providertest.FileCase {
	t.Helper()
	var cases []providertest.FileCase
	for _, name := range []string{"recent", "old", "subagent", "header"} {
		b, err := os.ReadFile("testdata/" + name + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, providertest.FileCase{Name: name, Files: map[string]string{".codex/sessions/2026/01/01/rollout-" + name + ".jsonl": string(b)}})
	}
	return cases
}
func factory(home string) provider.Provider { return codex.New(home) }

func indexCase(t testing.TB) providertest.FileCase {
	t.Helper()
	b, err := os.ReadFile("testdata/session_index.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return providertest.FileCase{Name: "index", Files: map[string]string{".codex/session_index.jsonl": string(b)}}
}

func externalImageCase(t testing.TB) providertest.FileCase {
	t.Helper()
	c := cases(t)[0]
	files := map[string]string{}
	for rel, data := range c.Files {
		files[rel] = strings.Replace(data, `"image_url":"data:image/png;base64,`, `"image_url":"https://example.com/a.png#`, 1)
	}
	return providertest.FileCase{Name: "external image", Files: files}
}
