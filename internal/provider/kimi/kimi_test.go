package kimi_test

import (
	"maps"
	"runtime"

	"strings"
	"testing"

	"asx/internal/provider"
	"asx/internal/provider/kimi"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return kimi.New(home) }

const macDesktop = "Library/Application Support/kimi-desktop/"

func desktop() string {
	switch runtime.GOOS {
	case "windows":
		return "AppData/Roaming/kimi-desktop/"
	case "linux":
		return ".config/kimi-desktop/"
	}
	return macDesktop
}

var root = desktop() + "daimon-share/daimon/runtime/kimi-code/home/sessions/wd_example_0000/"

const (
	workDirState = `{"title":"Explain the parser","isCustomTitle":false,"workDir":"/work/example","createdAt":"2026-01-01T01:00:00.000Z","updatedAt":"2026-01-01T01:30:01.000Z","custom":{"sessionKind":"conversation","conversationKey":"agent:main:conversation:key-main"}}`
	cwdState     = `{"id":"conv-future","title":"  Renamed by me  ","isCustomTitle":true,"cwd":"/work/example","createdAt":1767315600000,"updatedAt":1767315605000,"custom":{"sessionKind":"conversation","conversationKey":"agent:main:conversation:key-future"}}`
	mainRun      = `{"id":"ctitle-main","cwd":"/work/example","isCustomTitle":false,"custom":{"sessionKind":"conversation-title","runId":"agent:main:conversation:key-main"}}`
	futureRun    = `{"id":"ctitle-future","cwd":"/work/example","isCustomTitle":false,"custom":{"sessionKind":"conversation-title","runId":"agent:main:conversation:key-future"}}`
	strayRun     = `{"id":"ctitle-stray","cwd":"/work/example","custom":{"sessionKind":"conversation-title","runId":"agent:main:conversation:key-gone"}}`
)

func session(id, wire, state string) map[string]string {
	return map[string]string{root + id + "/agents/main/wire.jsonl": wire, root + id + "/state.json": state}
}

func with(files ...map[string]string) map[string]string {
	all := map[string]string{}
	for _, f := range files {
		maps.Copy(all, f)
	}
	return all
}

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: with(session("conv-main", providertest.Fixture(t, "main"), workDirState), session("ctitle-main", providertest.Fixture(t, "title"), mainRun), session("ctitle-stray", providertest.Fixture(t, "title"), strayRun))},
		{Name: "malformed", Files: session("conv-partial", providertest.Fixture(t, "malformed"), workDirState)},
		{Name: "future", Files: with(session("conv-future", providertest.Fixture(t, "future"), cwdState), session("ctitle-future", providertest.Fixture(t, "title"), futureRun))},
	}
}

func isTitleRun(rel string) bool { return strings.Contains(rel, "/ctitle-") }

func conversationsOnly(cs []providertest.FileCase) []providertest.FileCase {
	var out []providertest.FileCase
	for _, c := range cs {
		files := maps.Clone(c.Files)
		maps.DeleteFunc(files, func(rel, _ string) bool { return isTitleRun(rel) })
		out = append(out, providertest.FileCase{Name: c.Name, Files: files})
	}
	return out
}

var queue = desktop() + "message-queue-assets/"

const shotContent = "\x89PNG\r\n\x1a\n"

func imageCase(t testing.TB) providertest.FileCase {
	files := session("conv-image", providertest.Fixture(t, "image"), workDirState)
	files[root+"conv-image/media/f_example.png"] = shotContent
	files[root+"conv-image/media/meta/f_example.json"] = `{"version":1,"key":"example","name":"read.png","mediaType":"image/png"}`
	files[queue+"q1/shot.png"] = shotContent
	return providertest.FileCase{Name: "image", Files: files}
}

func TestSuite(t *testing.T) {
	cs := cases(t)
	endings := providertest.FileCase{Name: "endings", Files: session("conv-endings", providertest.Fixture(t, "endings"), workDirState)}
	all := append(cases(t), imageCase(t), endings)
	for i := range all {
		all[i].CanonicalPath = func(path string) string { return strings.Replace(path, desktop(), macDesktop, 1) }
	}
	providertest.Suite{New: factory, Contract: conversationsOnly(cs), Golden: all, Coverage: all, Unknown: []string{"future.thing", "context.append_loop_event/compaction.begin"}}.Run(t)
}
