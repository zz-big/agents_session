package claudecode

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	Session          model.Session
	Turns            assemble.Turns
	Anchors          map[string]int
	Responses        map[string]int
	AssistantRecords map[string]int
	Blocks           map[string]blockRef
	Inputs           map[string]int
	ToolResults      string
}
type blockRef struct {
	Turn int
	Item int
	Hash string
}

func newCheckpoint(source transcriptPath) *checkpoint {
	return &checkpoint{
		Session:          model.Session{Key: model.SessionKey{Agent: Agent, NativeID: source.id}, ParentID: source.parent},
		Turns:            assemble.NewTurns(),
		Anchors:          map[string]int{},
		Responses:        map[string]int{},
		AssistantRecords: map[string]int{},
		Blocks:           map[string]blockRef{},
		Inputs:           map[string]int{},
		ToolResults:      toolResultsDir(source),
	}
}

func toolResultsDir(source transcriptPath) string {
	root := strings.TrimSuffix(source.ref.Path, ".jsonl")
	if source.parent != nil {
		root = filepath.Dir(filepath.Dir(source.ref.Path))
	}
	return filepath.Join(root, "tool-results")
}

func blockHash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:8]) }

func (c *checkpoint) consistent() bool {
	if !c.Turns.Consistent() {
		return false
	}
	if c.ToolResults == "" || c.Anchors == nil || c.Responses == nil || c.Blocks == nil || c.Inputs == nil || c.AssistantRecords == nil {
		return false
	}
	for _, owners := range []map[string]int{c.AssistantRecords, c.Inputs, c.Anchors, c.Responses} {
		for _, seq := range owners {
			if !c.Turns.Has(seq) {
				return false
			}
		}
	}
	for _, b := range c.Blocks {
		if !c.Turns.Has(b.Turn) || b.Item < 0 || b.Item >= c.Turns.List[b.Turn].NextItem {
			return false
		}
	}
	return true
}
