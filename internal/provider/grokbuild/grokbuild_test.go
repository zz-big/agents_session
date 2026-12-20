package grokbuild_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/grokbuild"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return grokbuild.New(home) }

const (
	native     = ".grok/agent-host-daemon/projects/"
	legacy     = ".cursor/projects/"
	mainPath   = native + "work-example/agent-transcripts/session-main/session-main.jsonl"
	childPath  = legacy + "work-example/agent-transcripts/session-main/subagents/session-worker.jsonl"
	futurePath = native + "work-example/agent-transcripts/session-future/session-future.jsonl"
	oldMain    = legacy + "empty-window/agent-transcripts/session-main/session-main.jsonl"
	topChild   = "work-example/agent-transcripts/session-worker/session-worker.jsonl"
	oldOnly    = legacy + "work-example/agent-transcripts/session-old/session-old.jsonl"
	mainMeta   = ".grok/agent-host-daemon/sessions/session-main/meta.json"
	titleMeta  = `{"schemaVersion":1,"sessionId":"session-main","origin":"host-native","createdAtMs":1767229500000,"updatedAtMs":1767234600000,"title":"  Explain the parser  ","isArchived":false,"workspacePaths":["/work/example"]}`
)

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: map[string]string{mainPath: providertest.Fixture(t, "main"), mainMeta: titleMeta}},
		{Name: "child", Files: map[string]string{mainPath: providertest.Fixture(t, "main"), childPath: providertest.Fixture(t, "child")}},
		{Name: "malformed", Files: map[string]string{native + "work-example/agent-transcripts/session-partial/session-partial.jsonl": providertest.Fixture(t, "malformed")}},
		{Name: "future", Files: map[string]string{futurePath: providertest.Fixture(t, "future")}},
		{Name: "workspace", Files: map[string]string{
			native + "opaque-project-identifier/agent-transcripts/session-main/session-main.jsonl": strings.ReplaceAll(providertest.Fixture(t, "main"), "/work/example", "C:/work/example"),
			mainMeta: strings.ReplaceAll(titleMeta, "/work/example", "C:/work/example"),
		}},
	}
}

const imageContent = "\x89PNG\r\n\x1a\n"

func imageCase(t testing.TB) providertest.FileCase {
	return providertest.FileCase{Name: "image", Files: map[string]string{
		native + "work-example/agent-transcripts/session-image/session-image.jsonl": providertest.Fixture(t, "image"),
		native + "work-example/assets/image-one.png":                                imageContent,
		legacy + "other-project/assets/image-two.jpg":                               "jpeg",
	}}
}

func migratedCase(t testing.TB) providertest.FileCase {
	child := providertest.Fixture(t, "child")
	return providertest.FileCase{Name: "migrated", Files: map[string]string{
		mainPath: providertest.Fixture(t, "main"), oldMain: child, oldOnly: child,
		childPath: child, legacy + topChild: child + child, native + topChild: child + child,
	}}
}

func TestSuite(t *testing.T) {
	cs := cases(t)
	all := append(cases(t), imageCase(t))
	providertest.Suite{New: factory, Contract: cs, Golden: append(all, migratedCase(t)), Coverage: all, Unknown: []string{"future_marker"}}.Run(t)
	t.Run("workspace fingerprint isolates metadata changes and errors", func(t *testing.T) {
		home := t.TempDir()
		write := func(name, content string) {
			t.Helper()
			path := filepath.Join(home, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write(mainPath, providertest.Fixture(t, "main"))
		write(futurePath, providertest.Fixture(t, "future"))
		write(mainMeta, titleMeta)
		p := factory(home)
		ctx := context.Background()
		ref := model.SourceRef{Agent: grokbuild.Agent, Path: filepath.Join(home, mainPath)}
		other := model.SourceRef{Agent: grokbuild.Agent, Path: filepath.Join(home, futurePath)}
		fingerprints := func() map[model.SourceRef]model.Fingerprint {
			t.Helper()
			inv, err := p.Inventory(ctx)
			if err != nil {
				t.Fatal(err)
			}
			out := map[model.SourceRef]model.Fingerprint{}
			for _, unit := range inv.Units {
				out[unit.Ref] = unit.Fingerprint
			}
			if len(out) != 3 || out[ref] == "" || out[other] == "" {
				t.Fatalf("unexpected inventory: %v", out)
			}
			return out
		}
		initial := fingerprints()
		write(mainMeta, strings.ReplaceAll(titleMeta, "Explain the parser", "New title"))
		if after := fingerprints(); after[ref] != initial[ref] || after[other] != initial[other] {
			t.Fatal("title update changed transcript fingerprint")
		}
		write(mainMeta, strings.ReplaceAll(titleMeta, "/work/example", "/work/next"))
		if after := fingerprints(); after[ref] == initial[ref] || after[other] != initial[other] {
			t.Fatal("workspace update did not isolate the changed transcript")
		}
		write(mainMeta, "{")
		if after := fingerprints(); after[ref] == initial[ref] || after[other] != initial[other] {
			t.Fatal("unreadable workspace did not isolate the affected transcript")
		}
		if _, err := p.Identify(ctx, ref); !errors.Is(err, provider.ErrBroken) {
			t.Fatalf("invalid metadata was not reported: %v", err)
		}
		write(mainMeta, titleMeta)
		if after := fingerprints(); after[ref] != initial[ref] {
			t.Fatal("repaired workspace did not restore the stable fingerprint")
		}
	})
}
