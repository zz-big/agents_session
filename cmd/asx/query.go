package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"asx/internal/config"
	"asx/internal/readmodel"
	"asx/internal/redact"
	"asx/internal/service"
	"asx/internal/store"
)

type sessionRow struct {
	Machine *string `json:"machine,omitempty"`
	readmodel.Session
	TurnCount int `json:"turn_count"`
}

func machineField(o options, name string) *string {
	if !o.all {
		return nil
	}
	label := service.MachineLabel(name)
	return &label
}

func machineColumn(v *string) string {
	if v == nil {
		return ""
	}
	return *v + "  "
}

func list(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
	q := store.SessionQuery{Filter: o.filter, Limit: o.limit, Cursor: o.cursor}
	var page service.MergedPage[store.SessionSummary]
	err := gather(cfg, o, d, func(machines []service.Machine) (err error) {
		page, err = service.ListEverywhere(ctx, machines, q)
		return err
	}, func(s *service.Sessions) error {
		one, err := s.List(ctx, q)
		page.Next = one.Next
		for _, v := range one.Sessions {
			page.Items = append(page.Items, service.Placed[store.SessionSummary]{Value: v})
		}
		return err
	})
	if err != nil {
		return err
	}
	warn(d, page.Failed)
	rows := make([]sessionRow, 0, len(page.Items))
	for _, p := range page.Items {
		v := p.Value
		rows = append(rows, sessionRow{Machine: machineField(o, p.Machine), Session: readmodel.SessionOf(v.Session, v.Title), TurnCount: v.TurnCount})
	}
	if o.json {
		return writeJSON(w, struct {
			Sessions []sessionRow `json:"sessions"`
			Next     *string      `json:"next"`
		}{rows, nextValue(page.Next)})
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintln(w, "no sessions match")
		return err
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
		fmt.Fprintf(w, "%s%s/%s  %s  %s  repo=%s branch=%s%s\n", machineColumn(v.Machine), v.Agent, v.SessionID, localTime(v.LastActiveAt, d.location), clipLine(title, 80), clipLine(display(v.RepoID), 60), clipLine(display(v.Branch), 40), child)
	}
	nextCommand(w, o, page.Next)
	return nil
}

type hitRow struct {
	Machine   *string `json:"machine,omitempty"`
	Agent     string  `json:"agent"`
	SessionID string  `json:"session_id"`
	Field     string  `json:"field"`
	TurnSeq   *int    `json:"turn_seq"`
	ItemSeq   *int    `json:"item_seq"`
	Snippet   string  `json:"snippet"`
}

func search(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
	q := store.SearchQuery{Text: strings.Join(o.args, " "), Fields: o.fields, Filter: o.filter, Sort: o.sort, Limit: o.limit, Cursor: o.cursor}
	var page service.MergedPage[store.SearchHit]
	err := gather(cfg, o, d, func(machines []service.Machine) (err error) {
		page, err = service.SearchEverywhere(ctx, machines, q)
		return err
	}, func(s *service.Sessions) error {
		one, err := s.Search(ctx, q)
		page.Next = one.Next
		for _, v := range one.Hits {
			page.Items = append(page.Items, service.Placed[store.SearchHit]{Value: v})
		}
		return err
	})
	if err != nil {
		return err
	}
	warn(d, page.Failed)
	rows := make([]hitRow, 0, len(page.Items))
	for _, p := range page.Items {
		v := p.Value
		snippet := v.Snippet
		if !o.raw {
			snippet, _ = redact.Apply(snippet)
		}
		rows = append(rows, hitRow{Machine: machineField(o, p.Machine), Agent: string(v.Session.Key.Agent), SessionID: v.Session.Key.NativeID, Field: string(v.Field), TurnSeq: v.TurnSeq, ItemSeq: v.ItemSeq, Snippet: snippet})
	}
	if o.json {
		return writeJSON(w, struct {
			Hits []hitRow `json:"hits"`
			Next *string  `json:"next"`
		}{rows, nextValue(page.Next)})
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintln(w, "no matches")
		return err
	}
	type group struct {
		machine   *string
		agent, id string
		hits      []hitRow
	}
	var groups []group
	positions := map[string]int{}
	for _, hit := range rows {
		key := machineColumn(hit.Machine) + "\x00" + hit.Agent + "\x00" + hit.SessionID
		i, ok := positions[key]
		if !ok {
			i = len(groups)
			positions[key] = i
			groups = append(groups, group{machine: hit.Machine, agent: hit.Agent, id: hit.SessionID})
		}
		groups[i].hits = append(groups[i].hits, hit)
	}
	for _, g := range groups {
		fmt.Fprintf(w, "%s%s/%s\n", machineColumn(g.machine), g.agent, g.id)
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

type statsRow struct {
	Key           *string `json:"key"`
	Sessions      int     `json:"sessions"`
	Turns         int     `json:"turns"`
	KnownInput    *int64  `json:"known_input_tokens"`
	KnownOutput   *int64  `json:"known_output_tokens"`
	UnknownInput  int     `json:"unknown_input_turns"`
	UnknownOutput int     `json:"unknown_output_turns"`
}

func knownSubtotal(sum int64, unknownTurns, turns int) *int64 {
	if unknownTurns >= turns {
		return nil
	}
	return &sum
}
func statsView(v store.StatsRow) statsRow {
	return statsRow{Key: nextValue(v.Key), Sessions: v.Sessions, Turns: v.Turns,
		KnownInput:   knownSubtotal(v.InputTokens, v.UnknownInputTokens, v.Turns),
		KnownOutput:  knownSubtotal(v.OutputTokens, v.UnknownOutputTokens, v.Turns),
		UnknownInput: v.UnknownInputTokens, UnknownOutput: v.UnknownOutputTokens}
}

func stats(ctx context.Context, w io.Writer, s *service.Sessions, o options, d dependencies) error {
	values, err := s.Stats(ctx, store.StatsQuery{GroupBy: o.group, Filter: o.filter, Location: d.location})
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
		fmt.Fprintf(w, "%s  sessions=%d turns=%d known_input=%s known_output=%s unknown_input_turns=%d unknown_output_turns=%d\n", display(v.Key), v.Sessions, v.Turns, display(v.KnownInput), display(v.KnownOutput), v.UnknownInput, v.UnknownOutput)
	}
	return nil
}

func gather(cfg config.Config, o options, d dependencies, everywhere func([]service.Machine) error, one func(*service.Sessions) error) error {
	if o.all {
		machines, closeFn, err := openEverywhere(cfg, o, d)
		if err != nil {
			return err
		}
		return errors.Join(everywhere(machines), closeFn())
	}
	s, closeFn, err := openSessions(cfg, o, d)
	if err != nil {
		return err
	}
	return errors.Join(one(s), closeFn())
}
