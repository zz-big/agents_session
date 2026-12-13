package claudecode

import (
	"crypto/sha256"
	"encoding/hex"

	"asx/internal/model"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	Identity         string
	Session          model.Session
	Current          int
	Turns            []turnState
	Anchors          map[string]int
	Responses        map[string]int
	AssistantRecords map[string]int
	Blocks           map[string]blockRef
	Inputs           map[string]int
}
type blockRef struct {
	Turn int
	Item int
	Hash string
}

func newCheckpoint(source transcriptPath) *checkpoint {
	return &checkpoint{
		Checkpoint:       linefile.Checkpoint{Version: 2},
		Identity:         source.id,
		Session:          model.Session{Key: model.SessionKey{Agent: Agent, NativeID: source.id}, ParentID: source.parent},
		Current:          -1,
		Anchors:          map[string]int{},
		Responses:        map[string]int{},
		AssistantRecords: map[string]int{},
		Blocks:           map[string]blockRef{},
		Inputs:           map[string]int{},
	}
}

func blockHash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:8]) }

func (c *checkpoint) resumes(source transcriptPath) bool {
	if c.Identity != source.id || c.Current < -1 || c.Current >= len(c.Turns) {
		return false
	}
	if c.Anchors == nil || c.Responses == nil || c.Blocks == nil || c.Inputs == nil || c.AssistantRecords == nil {
		return false
	}
	validTurn := func(seq int) bool { return seq >= 0 && seq < len(c.Turns) }
	for _, owners := range []map[string]int{c.AssistantRecords, c.Inputs, c.Anchors, c.Responses} {
		for _, seq := range owners {
			if !validTurn(seq) {
				return false
			}
		}
	}
	for _, b := range c.Blocks {
		if !validTurn(b.Turn) || b.Item < 0 || b.Item >= c.Turns[b.Turn].NextItem {
			return false
		}
	}
	for i, t := range c.Turns {
		if t.Turn.Seq != i || t.NextItem < 0 || t.Pending == nil {
			return false
		}
	}
	return true
}
