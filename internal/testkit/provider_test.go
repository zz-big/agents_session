package testkit_test

import (
	"strings"
	"testing"

	"asx/internal/provider"
	"asx/internal/provider/providertest"
	"asx/internal/testkit"
)

func newFake(home string) provider.Provider { return testkit.NewProvider(home) }

var cases = []providertest.FileCase{
	{Name: "single", Files: map[string]string{".fake/s1.log": "hello\nworld\n"}},
	{Name: "bad line and partial tail", Files: map[string]string{".fake/s2.log": "one\n!broken\ntwo\nthr"}},
	{Name: "two sessions", Files: map[string]string{".fake/a.log": "x\n", ".fake/b.log": "y\nz\n"}},
	{Name: "line over 1MB", Files: map[string]string{".fake/big.log": "a\n" + strings.Repeat("x", 1<<20+7) + "\nb\n"}},
}

func TestFakeProviderMeetsContract(t *testing.T) {
	providertest.RunFile(t, newFake, cases)
}

func FuzzFakeProviderCursor(f *testing.F) {
	providertest.FuzzCursor(f, newFake, cases[1])
}
