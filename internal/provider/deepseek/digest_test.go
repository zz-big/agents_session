package deepseek

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestIsSHA256AcceptsOnlyLowercaseHexDigests(t *testing.T) {
	sum := sha256.Sum256(nil)
	good := hex.EncodeToString(sum[:])
	for s, want := range map[string]bool{good: true, good[:63]: false, "../" + good[3:]: false, "A" + good[1:]: false} {
		if isSHA256(s) != want {
			t.Errorf("isSHA256(%q) != %v", s, want)
		}
	}
}
