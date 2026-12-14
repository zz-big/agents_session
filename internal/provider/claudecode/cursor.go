package claudecode

import (
	"crypto/sha256"
	"encoding/base64"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Recording
	Anchors          lookup
	Responses        lookup
	AssistantRecords lookup
	Inputs           lookup
	Blocks           map[string]blockRef
	ToolResults      string
}

type blockRef struct {
	Turn int
	Item int
	Hash string
}

type lookup map[string]int

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.RawStdEncoding.EncodeToString(sum[:8])
}

func (l lookup) get(key string) (int, bool) { seq, ok := l[digest([]byte(key))]; return seq, ok }

func (l lookup) set(key string, seq int) { l[digest([]byte(key))] = seq }

func (c *checkpoint) block(key string) (blockRef, bool) {
	b, ok := c.Blocks[digest([]byte(key))]
	return b, ok
}

func (c *checkpoint) setBlock(key string, b blockRef) { c.Blocks[digest([]byte(key))] = b }

func newCheckpoint(source transcriptPath) *checkpoint {
	c := &checkpoint{
		Recording:        linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: source.id})},
		Anchors:          lookup{},
		Responses:        lookup{},
		AssistantRecords: lookup{},
		Inputs:           lookup{},
		Blocks:           map[string]blockRef{},
		ToolResults:      toolResultsDir(source),
	}
	if source.parent != nil {
		c.SetParent(*source.parent)
	}
	return c
}

func toolResultsDir(source transcriptPath) string {
	root := strings.TrimSuffix(source.ref.Path, ".jsonl")
	if source.parent != nil {
		root = filepath.Dir(filepath.Dir(source.ref.Path))
	}
	return filepath.Join(root, "tool-results")
}

func (c *checkpoint) consistent() bool {
	if c.ToolResults == "" || c.Anchors == nil || c.Responses == nil || c.Blocks == nil || c.Inputs == nil || c.AssistantRecords == nil {
		return false
	}
	for _, owners := range []lookup{c.AssistantRecords, c.Inputs, c.Anchors, c.Responses} {
		for _, seq := range owners {
			if !c.Has(seq) {
				return false
			}
		}
	}
	for _, b := range c.Blocks {
		if !c.Has(b.Turn) || b.Item < 0 || b.Item >= c.Turns[b.Turn].NextItem {
			return false
		}
	}
	return true
}
