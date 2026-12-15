package deepseek_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"asx/internal/provider"
	"asx/internal/provider/deepseek"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return deepseek.New(home) }

const root = ".dsh/sessions/--work-example--/"

func frames(plain []byte) []byte {
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		panic(err)
	}
	defer enc.Close()
	var out []byte
	for _, line := range strings.SplitAfter(string(plain), "\n") {
		if line != "" {
			out = enc.EncodeAll([]byte(line), out)
		}
	}
	return out
}

func session(id, log string) map[string]string {
	return map[string]string{root + id + "/session.v4.jsonl.zstd": log}
}

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: session("session-main", providertest.Fixture(t, "main")), Encode: frames},
		{Name: "malformed", Files: session("session-partial", providertest.Fixture(t, "malformed")), Encode: frames},
		{Name: "future", Files: session("session-future", providertest.Fixture(t, "future")), Encode: frames},
	}
}

const (
	objects     = ".dsh/attachments/v1/objects/"
	shotDigest  = "4c4b6a3be1314ab86138bef4314dde022e600960d8689a2c8f8631802d20dab6"
	shotContent = "\x89PNG\r\n\x1a\n"
)

func imageCase(t testing.TB) providertest.FileCase {
	files := session("session-image", string(frames([]byte(providertest.Fixture(t, "image")))))
	files[objects+shotDigest[:2]+"/"+shotDigest] = shotContent
	files[objects+"00/0000000000000000000000000000000000000000000000000000000000000000"] = "tampered"
	return providertest.FileCase{Name: "image", Files: files}
}

func TestANewerLogVersionIsReportedInsteadOfBeingMissedOrGuessed(t *testing.T) {
	log := string(frames([]byte(providertest.Fixture(t, "main"))))
	home := t.TempDir()
	dir := filepath.Join(home, filepath.FromSlash(root), "session-main")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"session.v3.jsonl.zstd", "session.v4.jsonl.zstd", "session.v5.jsonl.zstd"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := factory(home)
	inv, err := p.Inventory(t.Context())
	if err != nil || len(inv.Units) != 2 {
		t.Fatalf("units %+v, %v", inv.Units, err)
	}
	if _, err := p.Parse(t.Context(), inv.Units[0].Ref, nil, provider.Limits{}); err != nil {
		t.Errorf("current version: %v", err)
	}
	if _, err := p.Parse(t.Context(), inv.Units[1].Ref, nil, provider.Limits{}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("newer version: %v", err)
	}
	if _, err := p.Identify(t.Context(), inv.Units[1].Ref); err != nil {
		t.Errorf("project of the newer version: %v", err)
	}
}

func TestSuite(t *testing.T) {
	cs := cases(t)
	endings := providertest.FileCase{Name: "endings", Files: session("session-endings", providertest.Fixture(t, "endings")), Encode: frames}
	golden := append(cases(t), imageCase(t), endings)
	providertest.Suite{New: factory, Contract: cs, Golden: golden, Coverage: golden, Unknown: []string{"future/thing"}}.Run(t)
}
