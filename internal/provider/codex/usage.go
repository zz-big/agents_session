package codex

import (
	"encoding/json"

	"asx/internal/model"
)

type tokens struct{ In, Out, CacheRead, CacheWrite *int64 }

func readTokens(o object) tokens {
	return tokens{number(o, "input_tokens"), number(o, "output_tokens"), number(o, "cached_input_tokens"), number(o, "cache_write_input_tokens")}
}

func (t tokens) fields() [4]*int64 { return [4]*int64{t.In, t.Out, t.CacheRead, t.CacheWrite} }

func (t tokens) empty() bool {
	return t.In == nil && t.Out == nil && t.CacheRead == nil && t.CacheWrite == nil
}

// tokenCount handles one token_count event. A total equal to the previous one
// is a repeated notification. A total that grew is counted by its growth,
// which also covers a response whose own event is missing; the first total,
// or one that went down (reset), falls back to last_token_usage.
func (c *checkpoint) tokenCount(info object, ordinal json.RawMessage, turn *turnState, b *model.Batch) {
	last := readTokens(obj(info["last_token_usage"]))
	var total *tokens
	if t := readTokens(obj(info["total_token_usage"])); !t.empty() {
		total = &t
	}
	prev := c.PrevTotal
	if total != nil {
		c.PrevTotal = total
	}
	if turn == nil {
		return
	}
	amount := last
	if total != nil && prev != nil {
		cur, old := total.fields(), prev.fields()
		same, grew := true, true
		var diff [4]*int64
		for i := range cur {
			switch {
			case cur[i] == nil || old[i] == nil:
				same = same && cur[i] == old[i]
				diff[i] = last.fields()[i]
			case *cur[i] < *old[i]:
				same, grew = false, false
			default:
				same = same && *cur[i] == *old[i]
				d := *cur[i] - *old[i]
				diff[i] = &d
			}
		}
		if same {
			return
		}
		if grew {
			amount = tokens{diff[0], diff[1], diff[2], diff[3]}
		}
	}
	if amount.empty() || len(ordinal) == 0 || string(ordinal) == "null" {
		return
	}
	emitUsage(amount, "ordinal:"+string(ordinal), turn, b)
}

func emitUsage(t tokens, key string, turn *turnState, b *model.Batch) {
	if turn == nil || t.empty() || key == "" {
		return
	}
	b.Usage = append(b.Usage, model.Usage{Session: turn.Turn.Session, TurnSeq: turn.Turn.Seq, Key: key, InputTokens: t.In, OutputTokens: t.Out, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite})
}
