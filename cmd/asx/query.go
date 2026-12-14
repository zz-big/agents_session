package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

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

func machineField(all bool, name string) *string {
	if !all {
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

type listOptions struct {
	query
	page
}

func bindList(fs *flag.FlagSet, o *listOptions, c *common, loc *time.Location) func() error {
	o.query.bind(fs, "only sessions under the current working directory", "list this machine and every machine from asx remote, newest first")
	o.page.bind(fs)
	return func() error {
		if err := noArgs(c); err != nil {
			return err
		}
		if err := o.page.parse(fs); err != nil {
			return err
		}
		return o.query.parse(loc, true)
	}
}

func list(ctx context.Context, w io.Writer, cfg config.Config, c common, o listOptions, d dependencies) error {
	var page service.MergedPage[store.SessionSummary]
	err := withMachines(cfg, o.query, d, func(m opened) (err error) {
		page, err = service.ListEverywhere(ctx, m.machines, store.SessionQuery{Filter: m.filter, Limit: o.limit, Cursor: o.cursor})
		return err
	})
	if err != nil {
		return err
	}
	warn(d, page.Failed)
	rows := make([]sessionRow, 0, len(page.Items))
	for _, p := range page.Items {
		v := p.Value
		rows = append(rows, sessionRow{Machine: machineField(o.all, p.Machine), Session: readmodel.SessionOf(v.Session, v.Title), TurnCount: v.TurnCount})
	}
	if c.json {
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
	nextCommand(w, c, page.Next)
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

type searchOptions struct {
	query
	page
	raw    bool
	fields []store.SearchField
	sort   store.SearchSort
}

func bindSearch(fs *flag.FlagSet, o *searchOptions, c *common, loc *time.Location) func() error {
	o.query.bind(fs, "only sessions under the current working directory", "search this machine and every machine from asx remote, newest first")
	o.page.bind(fs)
	fs.BoolVar(&o.raw, "raw", false, "disable snippet redaction")
	fields := fs.String("fields", "", "comma-separated search fields")
	sort := fs.String("sort", "time", "time or relevance")
	return func() error {
		if len(c.args) == 0 {
			return errors.New("search requires text")
		}
		if err := o.page.parse(fs); err != nil {
			return err
		}
		if err := o.query.parse(loc, false); err != nil {
			return err
		}
		o.sort = store.SearchSort(*sort)
		if o.sort != store.SortTime && o.sort != store.SortRelevance {
			return errors.New("sort must be time or relevance")
		}
		if *fields == "" {
			return nil
		}
		for _, name := range strings.Split(*fields, ",") {
			f := store.SearchField(strings.TrimSpace(name))
			if len(store.KindsOf(f)) == 0 && f != store.FieldTitle {
				return fmt.Errorf("unknown search field %q", name)
			}
			o.fields = append(o.fields, f)
		}
		return nil
	}
}

func search(ctx context.Context, w io.Writer, cfg config.Config, c common, o searchOptions, d dependencies) error {
	var page service.MergedPage[store.SearchHit]
	err := withMachines(cfg, o.query, d, func(m opened) (err error) {
		q := store.SearchQuery{Text: strings.Join(c.args, " "), Fields: o.fields, Filter: m.filter, Sort: o.sort, Limit: o.limit, Cursor: o.cursor}
		page, err = service.SearchEverywhere(ctx, m.machines, q)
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
		rows = append(rows, hitRow{Machine: machineField(o.all, p.Machine), Agent: string(v.Session.Key.Agent), SessionID: v.Session.Key.NativeID, Field: string(v.Field), TurnSeq: v.TurnSeq, ItemSeq: v.ItemSeq, Snippet: snippet})
	}
	if c.json {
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
	nextCommand(w, c, page.Next)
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

type statsOptions struct {
	query
	group store.StatsGroup
}

func bindStats(fs *flag.FlagSet, o *statsOptions, c *common, loc *time.Location) func() error {
	o.query.bind(fs, "only sessions under the current working directory", "")
	group := fs.String("by", "agent", "agent, model, repo or day")
	return func() error {
		if err := noArgs(c); err != nil {
			return err
		}
		if err := o.query.parse(loc, false); err != nil {
			return err
		}
		o.group = store.StatsGroup(*group)
		switch o.group {
		case store.GroupAgent, store.GroupModel, store.GroupRepo, store.GroupDay:
			return nil
		}
		return errors.New("invalid stats group")
	}
}

func stats(ctx context.Context, w io.Writer, cfg config.Config, c common, o statsOptions, d dependencies) error {
	var values []store.StatsRow
	err := withMachines(cfg, o.query, d, func(m opened) (err error) {
		values, err = m.machines[0].Reader.Stats(ctx, store.StatsQuery{GroupBy: o.group, Filter: m.filter, Location: d.location})
		return err
	})
	if err != nil {
		return err
	}
	rows := make([]statsRow, 0, len(values))
	for _, v := range values {
		rows = append(rows, statsView(v))
	}
	if c.json {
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
