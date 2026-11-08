package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"asx/internal/export"
	"asx/internal/service"
	"asx/internal/store"
)

type sessionRow struct {
	export.Session
	TurnCount int `json:"turn_count"`
}

func list(ctx context.Context, w io.Writer, s *service.Sessions, o options, loc *time.Location) error {
	page, err := s.List(ctx, store.SessionQuery{Filter: o.filter, Limit: o.limit, Cursor: o.cursor})
	if err != nil {
		return err
	}
	rows := make([]sessionRow, 0, len(page.Sessions))
	for _, v := range page.Sessions {
		rows = append(rows, sessionRow{Session: export.Describe(store.SessionDetail{Session: v.Session, Title: v.Title}).Session, TurnCount: v.TurnCount})
	}
	if o.json {
		return writeJSON(w, struct {
			Sessions []sessionRow `json:"sessions"`
			Next     *string      `json:"next"`
		}{rows, nextValue(page.Next)})
	}
	for _, v := range rows {
		title := "untitled"
		if v.Title != nil {
			title = *v.Title
		}
		child := ""
		if v.ParentID != nil {
			child = " subagent"
		}
		fmt.Fprintf(w, "%s/%s  %s  %s  repo=%s branch=%s%s\n", v.Agent, v.SessionID, localTime(v.LastActiveAt, loc), clipLine(title, 80), clipLine(display(v.RepoID), 60), clipLine(display(v.Branch), 40), child)
	}
	nextCommand(w, o, page.Next)
	return nil
}

type hitRow struct {
	Agent     string `json:"agent"`
	SessionID string `json:"session_id"`
	Field     string `json:"field"`
	TurnSeq   *int   `json:"turn_seq"`
	ItemSeq   *int   `json:"item_seq"`
	Snippet   string `json:"snippet"`
}

func search(ctx context.Context, w io.Writer, s *service.Sessions, o options) error {
	page, err := s.Search(ctx, store.SearchQuery{Text: strings.Join(o.args, " "), Fields: o.fields, Filter: o.filter, Sort: o.sort, Limit: o.limit, Cursor: o.cursor})
	if err != nil {
		return err
	}
	rows := make([]hitRow, 0, len(page.Hits))
	for _, v := range page.Hits {
		rows = append(rows, hitRow{Agent: string(v.Session.Agent), SessionID: v.Session.NativeID, Field: string(v.Field), TurnSeq: v.TurnSeq, ItemSeq: v.ItemSeq, Snippet: v.Snippet})
	}
	if o.json {
		return writeJSON(w, struct {
			Hits []hitRow `json:"hits"`
			Next *string  `json:"next"`
		}{rows, nextValue(page.Next)})
	}
	type group struct {
		agent, id string
		hits      []hitRow
	}
	var groups []group
	positions := map[string]int{}
	for _, hit := range rows {
		key := hit.Agent + "\x00" + hit.SessionID
		i, ok := positions[key]
		if !ok {
			i = len(groups)
			positions[key] = i
			groups = append(groups, group{agent: hit.Agent, id: hit.SessionID})
		}
		groups[i].hits = append(groups[i].hits, hit)
	}
	for _, g := range groups {
		fmt.Fprintf(w, "%s/%s\n", g.agent, g.id)
		for _, h := range g.hits {
			position := "title"
			if h.TurnSeq != nil {
				position = fmt.Sprintf("turn %d item %s", *h.TurnSeq, display(h.ItemSeq))
			}
			fmt.Fprintf(w, "  [%s, %s] %s\n", h.Field, position, clipLine(h.Snippet, store.SnippetRunes))
		}
	}
	nextCommand(w, o, page.Next)
	return nil
}

// statsRow reports known subtotals next to the number of turns that could not
// contribute. A subtotal is null when no turn contributed: a sum over nothing
// known is unknown, not 0 (app.md).
type statsRow struct {
	Key           *string  `json:"key"`
	Sessions      int      `json:"sessions"`
	Turns         int      `json:"turns"`
	KnownInput    *int64   `json:"known_input_tokens"`
	KnownOutput   *int64   `json:"known_output_tokens"`
	KnownCost     *float64 `json:"known_cost_usd"`
	UnknownInput  int      `json:"unknown_input_turns"`
	UnknownOutput int      `json:"unknown_output_turns"`
	UnknownCost   int      `json:"unknown_cost_turns"`
}

func knownSubtotal[T int64 | float64](sum T, unknownTurns, turns int) *T {
	if unknownTurns >= turns {
		return nil
	}
	return &sum
}
func statsView(v store.StatsRow) statsRow {
	return statsRow{Key: nextValue(v.Key), Sessions: v.Sessions, Turns: v.Turns,
		KnownInput:   knownSubtotal(v.InputTokens, v.UnknownInputTokens, v.Turns),
		KnownOutput:  knownSubtotal(v.OutputTokens, v.UnknownOutputTokens, v.Turns),
		KnownCost:    knownSubtotal(v.CostUSD, v.UnknownCost, v.Turns),
		UnknownInput: v.UnknownInputTokens, UnknownOutput: v.UnknownOutputTokens, UnknownCost: v.UnknownCost}
}

func stats(ctx context.Context, w io.Writer, s *service.Sessions, o options, loc *time.Location) error {
	values, err := s.Stats(ctx, store.StatsQuery{GroupBy: o.group, Filter: o.filter, Location: loc})
	if err != nil {
		return err
	}
	rows := make([]statsRow, 0, len(values))
	for _, v := range values {
		rows = append(rows, statsView(v))
	}
	if o.json {
		return writeJSON(w, struct {
			Groups []statsRow `json:"groups"`
			Next   *string    `json:"next"`
		}{rows, nil})
	}
	for _, v := range rows {
		fmt.Fprintf(w, "%s  sessions=%d turns=%d known_input=%s known_output=%s known_cost_usd=%s unknown_input_turns=%d unknown_output_turns=%d unknown_cost_turns=%d\n", display(v.Key), v.Sessions, v.Turns, display(v.KnownInput), display(v.KnownOutput), display(v.KnownCost), v.UnknownInput, v.UnknownOutput, v.UnknownCost)
	}
	return nil
}
