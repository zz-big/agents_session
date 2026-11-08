package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/store"
)

// BenchmarkApply writes batches shaped like a Codex rollout: one session,
// a few turns, many items with text, tool calls and usage rows.
func BenchmarkApply(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "bench.db"), ReadWrite)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	text := strings.Repeat("some words of tool output and reasoning ", 50)
	ctx := context.Background()
	n := 0
	for b.Loop() {
		k := model.SessionKey{Agent: "codex", NativeID: fmt.Sprint(n)}
		batch := model.Batch{Sessions: []model.Session{{Key: k}}}
		for t := 0; t < 4; t++ {
			batch.Turns = append(batch.Turns, model.Turn{Session: k, Seq: t, End: model.TurnCompleted})
			for i := 0; i < 50; i++ {
				kind := []model.ItemKind{model.ItemUserMessage, model.ItemToolCall, model.ItemToolResult, model.ItemReasoning, model.ItemAssistantMessage}[i%5]
				batch.Items = append(batch.Items, model.Item{Session: k, TurnSeq: t, Seq: i, Kind: kind, Text: &text, Bytes: int64(len(text))})
				if kind == model.ItemToolCall {
					batch.ToolCalls = append(batch.ToolCalls, model.ToolCall{Session: k, TurnSeq: t, ItemSeq: i, Name: "shell"})
				}
				batch.Usage = append(batch.Usage, model.Usage{Session: k, TurnSeq: t, Key: fmt.Sprint(t, i)})
			}
		}
		st := store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: fmt.Sprint("/", n)}}
		if err := s.Apply(ctx, st, batch); err != nil {
			b.Fatal(err)
		}
		n++
	}
}
