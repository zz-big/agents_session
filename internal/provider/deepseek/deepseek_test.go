package deepseek_test

import (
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

func TestSuite(t *testing.T) {
	cs := cases(t)
	endings := providertest.FileCase{Name: "endings", Files: session("session-endings", providertest.Fixture(t, "endings")), Encode: frames}
	golden := append(cases(t), imageCase(t), endings)
	providertest.Suite{New: factory, Contract: cs, Golden: golden, Coverage: golden, Unknown: []string{"future/thing"}}.Run(t)
}
