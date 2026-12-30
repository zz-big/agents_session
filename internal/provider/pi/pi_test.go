package pi_test

import (
	"testing"

	"asx/internal/provider"
	"asx/internal/provider/pi"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return pi.New(home) }

const root = ".pi/agent/sessions/--Users-me-team-project--/"

func session(file, log string) map[string]string {
	return map[string]string{root + file: log}
}

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: session("2026-01-01T00-00-00-000Z_session-main.jsonl", providertest.Fixture(t, "main"))},
		{Name: "fork", Files: session("2026-01-01T01-00-00-000Z_session-fork.jsonl", providertest.Fixture(t, "fork"))},
		{Name: "malformed", Files: session("2026-01-01T02-00-00-000Z_session-bad.jsonl", providertest.Fixture(t, "malformed"))},
		{Name: "future", Files: session("2026-01-01T03-00-00-000Z_session-future.jsonl", providertest.Fixture(t, "future"))},
	}
}

func TestSuite(t *testing.T) {
	cs := cases(t)
	providertest.Suite{New: factory, Contract: cs, Golden: cs, Coverage: cs, Unknown: []string{"future_entry"}}.Run(t)
}
