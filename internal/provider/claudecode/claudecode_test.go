package claudecode_test

import (
	"testing"

	"asx/internal/provider"
	"asx/internal/provider/claudecode"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return claudecode.New(home) }

const mainPath = ".claude/projects/example/session-main.jsonl"
const childPath = ".claude/projects/example/session-main/subagents/agent-worker.jsonl"

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: map[string]string{mainPath: providertest.Fixture(t, "main")}},
		{Name: "child", Files: map[string]string{mainPath: providertest.Fixture(t, "main"), childPath: providertest.Fixture(t, "child")}},
		{Name: "malformed", Files: map[string]string{".claude/projects/example/session-partial.jsonl": providertest.Fixture(t, "malformed")}},
	}
}
