package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"asx/internal/store"
)

// Stats aggregates usage per turn in SQL; grouping happens in Go so the
// caller's time zone is applied exactly for GroupDay.
func (s *database) Stats(ctx context.Context, q store.StatsQuery) ([]store.StatsRow, error) {
	switch q.GroupBy {
	case store.GroupAgent, store.GroupModel, store.GroupRepo, store.GroupDay:
	default:
		return nil, fmt.Errorf("sqlite: stats: unknown group %q", q.GroupBy)
	}
	loc := q.Location
	if loc == nil {
		loc = time.UTC
	}
	where, args := sessionWhere(q.Filter)
	query := `SELECT s.agent, s.native_id, s.repo_id, t.model, t.started_at,
		u.input, u.output, u.cost, u.has_input, u.has_output, u.has_cost
		FROM turns t JOIN sessions s ON s.agent=t.agent AND s.native_id=t.session
		LEFT JOIN (SELECT agent, session, turn,
			sum(input) AS input, sum(output) AS output, sum(cost_usd) AS cost,
			max(input IS NOT NULL) AS has_input, max(output IS NOT NULL) AS has_output, max(cost_usd IS NOT NULL) AS has_cost
			FROM usage GROUP BY agent, session, turn) u
		  ON u.agent=t.agent AND u.session=t.session AND u.turn=t.seq
		WHERE ` + where
	rows, err := s.r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type group struct {
		row      store.StatsRow
		sessions map[string]bool
	}
	groups := map[string]*group{}
	for rows.Next() {
		var agent, session string
		var repoID, mdl sql.NullString
		var started, in, out, hasInput, hasOutput, hasCost sql.NullInt64
		var cost sql.NullFloat64
		if err = rows.Scan(&agent, &session, &repoID, &mdl, &started, &in, &out, &cost, &hasInput, &hasOutput, &hasCost); err != nil {
			return nil, err
		}
		var key string
		switch q.GroupBy {
		case store.GroupAgent:
			key = agent
		case store.GroupModel:
			key = mdl.String
		case store.GroupRepo:
			key = repoID.String
		case store.GroupDay:
			if started.Valid {
				key = time.UnixMilli(started.Int64).In(loc).Format("2006-01-02")
			}
		}
		g := groups[key]
		if g == nil {
			g = &group{row: store.StatsRow{Key: key}, sessions: map[string]bool{}}
			groups[key] = g
		}
		g.sessions[agent+"\x00"+session] = true
		g.row.Turns++
		g.row.InputTokens += in.Int64
		g.row.OutputTokens += out.Int64
		g.row.CostUSD += cost.Float64
		if hasInput.Int64 == 0 {
			g.row.UnknownInputTokens++
		}
		if hasOutput.Int64 == 0 {
			g.row.UnknownOutputTokens++
		}
		if hasCost.Int64 == 0 {
			g.row.UnknownCost++
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := make([]store.StatsRow, 0, len(groups))
	for _, g := range groups {
		g.row.Sessions = len(g.sessions)
		out = append(out, g.row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
