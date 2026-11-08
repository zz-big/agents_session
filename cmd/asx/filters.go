package main

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"asx/internal/model"
	"asx/internal/store"
)

// filterOptions owns the one mapping from CLI syntax to the shared session
// filter. Query handlers receive typed filters, never raw dates or enum text.
type filterOptions struct {
	agents, models                        stringsFlag
	repo, branch, subagents, since, until string
}

func (f *filterOptions) bind(fs *flag.FlagSet) {
	fs.Var(&f.agents, "agent", "agent filter (repeatable)")
	fs.Var(&f.models, "model", "model filter (repeatable)")
	fs.StringVar(&f.repo, "repo", "", "canonical repository ID")
	fs.StringVar(&f.branch, "branch", "", "branch")
	fs.StringVar(&f.subagents, "subagents", "", "only or exclude")
	fs.StringVar(&f.since, "since", "", "inclusive local date or RFC3339")
	fs.StringVar(&f.until, "until", "", "exclusive local date or RFC3339")
}
func (f filterOptions) query(loc *time.Location) (store.SessionFilter, error) {
	q := store.SessionFilter{Models: f.models}
	for _, a := range f.agents {
		q.Agents = append(q.Agents, model.Agent(a))
	}
	if f.repo != "" {
		q.RepoID = &f.repo
	}
	if f.branch != "" {
		q.Branch = &f.branch
	}
	switch f.subagents {
	case "":
	case "only":
		v := true
		q.Subagent = &v
	case "exclude":
		v := false
		q.Subagent = &v
	default:
		return q, errors.New("subagents must be only or exclude")
	}
	var err error
	if q.Since, err = parseDate(f.since, loc); err != nil {
		return q, err
	}
	if q.Until, err = parseDate(f.until, loc); err != nil {
		return q, err
	}
	if q.Since != nil && q.Until != nil && !q.Since.Before(*q.Until) {
		return q, errors.New("since must be before until")
	}
	return q, nil
}
func parseDate(s string, loc *time.Location) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	if loc == nil {
		loc = time.Local
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02", s, loc)
	}
	if err != nil {
		return nil, fmt.Errorf("invalid date %q", s)
	}
	return &t, nil
}
