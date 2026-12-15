package grokbuild_test

import (
	"testing"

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
}
