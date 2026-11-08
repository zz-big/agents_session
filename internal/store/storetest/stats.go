package storetest

import (
	"context"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/store"
)

// runStats checks store.StatsQuery semantics: grouping, distinct sessions,
// sums over known values only, and the unknown counts.
func runStats(t *testing.T, open func(t *testing.T) store.Store) {
	ctx := context.Background()
	a := model.SessionKey{Agent: "a", NativeID: "s1"}
	b := model.SessionKey{Agent: "b", NativeID: "s2"}
	day1 := time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC) // 2026-01-02 in UTC+8
	day2 := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	seed := func(t *testing.T) store.Store {
		st := open(t)
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: a, RepoID: ptr("example.com/team/one"), LastActiveAt: ptr(day2)}},
			Turns: []model.Turn{
				{Session: a, Seq: 0, StartedAt: ptr(day1), Model: ptr("m1"), End: model.TurnCompleted},
				{Session: a, Seq: 1, StartedAt: ptr(day2), Model: ptr("m2"), End: model.TurnCompleted},
				{Session: a, Seq: 2, End: model.TurnOpen}, // unknown model and start
			},
			Usage: []model.Usage{
				{Session: a, TurnSeq: 0, Key: "r1", InputTokens: ptr(int64(10)), OutputTokens: ptr(int64(1)), CostUSD: ptr(0.5)},
				{Session: a, TurnSeq: 0, Key: "r2", InputTokens: ptr(int64(20)), OutputTokens: ptr(int64(2))},
				{Session: a, TurnSeq: 1, Key: "r3", OutputTokens: ptr(int64(4))},
				// turn 2 has no usage at all
			},
		})
		mustApply(t, st, stB, model.Batch{
			Sessions: []model.Session{{Key: b, LastActiveAt: ptr(day1)}},
			Turns:    []model.Turn{{Session: b, Seq: 0, StartedAt: ptr(day1), Model: ptr("m1"), End: model.TurnCompleted}},
			Usage:    []model.Usage{{Session: b, TurnSeq: 0, Key: "r1", InputTokens: ptr(int64(100)), OutputTokens: ptr(int64(8)), CostUSD: ptr(1.0)}},
		})
		return st
	}
	stats := func(t *testing.T, st store.Store, q store.StatsQuery) []store.StatsRow {
		t.Helper()
		rows, err := st.Stats(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}

	t.Run("stats: by agent sums known values and counts unknowns", func(t *testing.T) {
		st := seed(t)
		equal(t, stats(t, st, store.StatsQuery{GroupBy: store.GroupAgent}), []store.StatsRow{
			// turn 1 has output but no input; turn 2 has no usage at all
			{Key: "a", Sessions: 1, Turns: 3, InputTokens: 30, OutputTokens: 7, CostUSD: 0.5, UnknownInputTokens: 2, UnknownOutputTokens: 1, UnknownCost: 2},
			{Key: "b", Sessions: 1, Turns: 1, InputTokens: 100, OutputTokens: 8, CostUSD: 1.0},
		})
	})

	t.Run("stats: by model groups turns and counts distinct sessions", func(t *testing.T) {
		st := seed(t)
		equal(t, stats(t, st, store.StatsQuery{GroupBy: store.GroupModel}), []store.StatsRow{
			{Key: "", Sessions: 1, Turns: 1, UnknownInputTokens: 1, UnknownOutputTokens: 1, UnknownCost: 1},
			{Key: "m1", Sessions: 2, Turns: 2, InputTokens: 130, OutputTokens: 11, CostUSD: 1.5},
			{Key: "m2", Sessions: 1, Turns: 1, OutputTokens: 4, UnknownInputTokens: 1, UnknownCost: 1}, // input unknown, not 0
		})
	})

	t.Run("stats: by repo id", func(t *testing.T) {
		st := seed(t)
		rows := stats(t, st, store.StatsQuery{GroupBy: store.GroupRepo})
		equal(t, len(rows), 2)
		equal(t, rows[0].Key, "")
		equal(t, rows[1].Key, "example.com/team/one")
		equal(t, rows[1].Turns, 3)
	})

	t.Run("stats: by day uses the given time zone", func(t *testing.T) {
		st := seed(t)
		utc := stats(t, st, store.StatsQuery{GroupBy: store.GroupDay})
		equal(t, keysOf(utc), []string{"", "2026-01-01", "2026-01-02"})
		plus8 := stats(t, st, store.StatsQuery{GroupBy: store.GroupDay, Location: time.FixedZone("UTC+8", 8*3600)})
		equal(t, keysOf(plus8), []string{"", "2026-01-02"})
		equal(t, plus8[1].Turns, 3)
	})

	t.Run("stats: session filter applies", func(t *testing.T) {
		st := seed(t)
		rows := stats(t, st, store.StatsQuery{GroupBy: store.GroupAgent, Filter: store.SessionFilter{Agents: []model.Agent{"b"}}})
		equal(t, keysOf(rows), []string{"b"})
		rows = stats(t, st, store.StatsQuery{GroupBy: store.GroupModel, Filter: store.SessionFilter{Models: []string{"m2"}}})
		equal(t, keysOf(rows), []string{"", "m1", "m2"}) // the session matches; all its turns count
	})

	t.Run("stats: unknown group is an error", func(t *testing.T) {
		st := seed(t)
		if _, err := st.Stats(ctx, store.StatsQuery{GroupBy: "nope"}); err == nil {
			t.Fatal("unknown GroupBy accepted")
		}
	})
}

func keysOf(rows []store.StatsRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Key)
	}
	return out
}
