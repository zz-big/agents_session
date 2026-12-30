package pi

import (
	"crypto/sha256"
	"encoding/base64"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Recording
	Anchors lookup
	Calls   lookup
	Titled  bool
}

type lookup map[string]int

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.RawStdEncoding.EncodeToString(sum[:8])
}

func (l lookup) get(key string) (int, bool) { seq, ok := l[digest([]byte(key))]; return seq, ok }

func (l lookup) set(key string, seq int) { l[digest([]byte(key))] = seq }

func newCheckpoint(id string) *checkpoint {
	return &checkpoint{
		Recording: linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: id})},
		Anchors:   lookup{},
		Calls:     lookup{},
	}
}

func (c *checkpoint) consistent() bool {
	if c.Anchors == nil || c.Calls == nil {
		return false
	}
	for _, owners := range []lookup{c.Anchors, c.Calls} {
		for _, seq := range owners {
			if !c.Has(seq) {
				return false
			}
		}
	}
	return true
}
