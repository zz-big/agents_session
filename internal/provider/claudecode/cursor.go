package claudecode

import (
	"crypto/sha256"
	"encoding/hex"

	"asx/internal/model"
	"asx/internal/provider/linefile"
)

// checkpoint contains identities and pending linkage, never full message
// bodies. Completed turns remain addressable for late results and usage.
type checkpoint struct {
	Version int
	linefile.Position
	Identity         string
	Session          model.Session
	Current          int
	Turns            []turnState
	Anchors          map[string]int // record UUID -> input context for subsequent responses
	Responses        map[string]int // message.id -> stored response owner
	AssistantRecords map[string]int // record UUID -> stored owner, including legacy records without message.id
	Blocks           map[string]blockRef
	Inputs           map[string]int // native input aliases -> owning turn; no prompt bodies
}
type blockRef struct {
	Turn int
	Item int
	Hash string
}

func newCheckpoint(source transcriptPath) checkpoint {
	return checkpoint{
		Version:          2,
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

// blockHash identifies a block's content to detect repeated or updated
// blocks. Collisions only matter between versions of one block key, so 64
// bits are ample and keep the per-block cursor entry small.
func blockHash(data []byte) string                 { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:8]) }
func (c checkpoint) encode() (model.Cursor, error) { return linefile.Encode(c) }
func decode(cur model.Cursor, source transcriptPath) (checkpoint, bool) {
	initial := newCheckpoint(source)
	if len(cur) == 0 {
		return initial, true
	}
	var c checkpoint
	if !linefile.Decode(cur, &c) || c.Version != 2 || !c.Valid() || c.Identity != initial.Identity || c.Current < -1 || c.Current >= len(c.Turns) {
		return initial, false
	}
	if c.Anchors == nil || c.Responses == nil || c.Blocks == nil || c.Inputs == nil || c.AssistantRecords == nil {
		return initial, false
	}
	validTurn := func(seq int) bool { return seq >= 0 && seq < len(c.Turns) }
	for _, owners := range []map[string]int{c.AssistantRecords, c.Inputs, c.Anchors, c.Responses} {
		for _, seq := range owners {
			if !validTurn(seq) {
				return initial, false
			}
		}
	}
	for _, b := range c.Blocks {
		if !validTurn(b.Turn) || b.Item < 0 || b.Item >= c.Turns[b.Turn].NextItem {
			return initial, false
		}
	}
	for i, t := range c.Turns {
		if t.Turn.Seq != i || t.NextItem < 0 || t.Pending == nil {
			return initial, false
		}
	}
	return c, true
}
