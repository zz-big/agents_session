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
	"asx/internal/store"
)

type sessionRow struct {
	readmodel.Session
	TurnCount int `json:"turn_count"`
}

type listOptions struct {
	query
	page
}

func bindList(fs *flag.FlagSet, o *listOptions, c *common, loc *time.Location) func() error {
	o.query.bind(fs, "only sessions under the current working directory")
	o.page.bind(fs)
	return func() error {
		if err := noArgs(c); err != nil {
			return err
		}
		return o.query.parse(loc, true)
	}
}

func list(ctx context.Context, w io.Writer, cfg config.Config, c common, o listOptions, d dependencies) error {
	var page store.SessionPage
	err := withReader(cfg, o.query, d, func(r store.Reader, filter store.SessionFilter) (err error) {
		page, err = r.ListSessions(ctx, store.SessionQuery{Filter: filter, Limit: o.limit, Cursor: o.cursor})
		return err
	})
	if err != nil {
		return err
	}
	rows := make([]sessionRow, 0, len(page.Sessions))
	for _, v := range page.Sessions {
		rows = append(rows, sessionRow{Session: readmodel.SessionOf(v.Session, v.Title), TurnCount: v.TurnCount})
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
		fmt.Fprintf(w, "%s/%s  %s  %s  repo=%s branch=%s%s\n", v.Agent, v.SessionID, localTime(v.LastActiveAt, d.location), clipLine(title, 80), clipLine(display(v.RepoID), 60), clipLine(display(v.Branch), 40), child)
	}
	nextCommand(w, c, page.Next)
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

type searchOptions struct {
	query
	page
	raw    bool
	fields []store.SearchField
	sort   store.SearchSort
}

func bindSearch(fs *flag.FlagSet, o *searchOptions, c *common, loc *time.Location) func() error {
	o.query.bind(fs, "only sessions under the current working directory")
	o.page.bind(fs)
	fs.BoolVar(&o.raw, "raw", false, "disable snippet redaction")
	fields := fs.String("fields", "", "comma-separated search fields")
	fs.Var(oneOf(&o.sort, store.SortTime, store.SortTime, store.SortRelevance), "sort", "time or relevance")
	return func() error {
		if len(c.args) == 0 {
			return errors.New("search requires text")
		}
		if err := o.query.parse(loc, false); err != nil {
			return err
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
	var page store.SearchPage
	err := withReader(cfg, o.query, d, func(r store.Reader, filter store.SessionFilter) (err error) {
		page, err = r.Search(ctx, store.SearchQuery{Text: strings.Join(c.args, " "), Fields: o.fields, Filter: filter, Sort: o.sort, Limit: o.limit, Cursor: o.cursor})
		return err
	})
	if err != nil {
		return err
	}
	rows := make([]hitRow, 0, len(page.Hits))
	for _, v := range page.Hits {
		snippet := v.Snippet
		if !o.raw {
			snippet, _ = redact.Apply(snippet)
		}
		rows = append(rows, hitRow{Agent: string(v.Session.Key.Agent), SessionID: v.Session.Key.NativeID, Field: string(v.Field), TurnSeq: v.TurnSeq, ItemSeq: v.ItemSeq, Snippet: snippet})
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
	o.query.bind(fs, "only sessions under the current working directory")
	fs.Var(oneOf(&o.group, store.GroupAgent, store.GroupAgent, store.GroupModel, store.GroupRepo, store.GroupDay), "by", "agent, model, repo or day")
	return func() error {
		if err := noArgs(c); err != nil {
			return err
		}
		return o.query.parse(loc, false)
	}
}

func stats(ctx context.Context, w io.Writer, cfg config.Config, c common, o statsOptions, d dependencies) error {
	var values []store.StatsRow
	err := withReader(cfg, o.query, d, func(r store.Reader, filter store.SessionFilter) (err error) {
		values, err = r.Stats(ctx, store.StatsQuery{GroupBy: o.group, Filter: filter, Location: d.location})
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
