package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/textindex"
)

// hitPos is a position in hit order: Rank (under SortRelevance only), the
// session keys, then turn and item seq, which are -1 for the title hit so it
// comes first within its session.
type hitPos struct {
	Rank    *float64   `json:"r,omitempty"`
	Session sessionPos `json:"s"`
	Turn    int64      `json:"t"`
	Seq     int64      `json:"q"`
}

func (p hitPos) args() []any {
	a := append(p.Session.args(), p.Turn, p.Seq)
	if p.Rank != nil {
		a = append([]any{*p.Rank}, a...)
	}
	return a
}

// Search runs entirely in SQL: FTS match over textindex tokens, kind and
// session filters, ordering and keyset paging. Text is read only for the
// hits of the page, to build their snippets.
func (s *database) Search(ctx context.Context, q store.SearchQuery) (store.SearchPage, error) {
	var after *hitPos
	if q.Cursor != "" {
		after = &hitPos{}
		if err := store.DecodeCursor(q, q.Cursor, after); err != nil {
			return store.SearchPage{}, err
		}
	}
	groups := textindex.Query(q.Text)
	if len(groups) == 0 {
		return store.SearchPage{}, nil
	}
	plan, ok, err := planSearch(q, ftsMatch(groups), after)
	if err != nil || !ok {
		return store.SearchPage{}, err
	}
	tx, err := s.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return store.SearchPage{}, err
	}
	defer tx.Rollback()
	rows, next, err := plan.run(ctx, tx)
	if err != nil {
		return store.SearchPage{}, err
	}
	out := store.SearchPage{}
	if next != nil {
		out.Next = store.EncodeCursor(q, *next)
	}
	if out.Hits, err = withSnippets(ctx, tx, rows, groups); err != nil {
		return store.SearchPage{}, err
	}
	return out, tx.Commit()
}

// ftsMatch renders query groups as an FTS5 expression: one quoted phrase per
// group, a prefix star on prefix groups, all ANDed. Tokens come from
// textindex, so the FTS tokenizer only splits on the spaces between them.
func ftsMatch(groups []textindex.Group) string {
	terms := make([]string, len(groups))
	for i, g := range groups {
		terms[i] = `"` + strings.ReplaceAll(strings.Join(g.Tokens, " "), `"`, `""`) + `"`
		if g.Prefix {
			terms[i] += "*"
		}
	}
	return strings.Join(terms, " AND ")
}

// searchPlan is the SQL for one page of hits; it selects limit+1 rows so the
// extra row tells whether a next page exists.
type searchPlan struct {
	query     string
	args      []any
	limit     int
	relevance bool
}

// planSearch builds the page query. ok is false when the fields select
// nothing that can match.
func planSearch(q store.SearchQuery, match string, after *hitPos) (plan searchPlan, ok bool, err error) {
	plan.relevance = q.Sort == store.SortRelevance
	plan.limit = store.PageSize(q.Limit)
	if after != nil && plan.relevance != (after.Rank != nil) {
		return plan, false, fmt.Errorf("%w: sort mismatch", store.ErrInvalidCursor)
	}
	fields := q.Fields
	if len(fields) == 0 {
		fields = store.DefaultSearchFields
	}
	var kinds []any
	wantTitle := false
	for _, f := range fields {
		wantTitle = wantTitle || f == store.FieldTitle
		for _, k := range store.KindsOf(f) {
			kinds = append(kinds, string(k))
		}
	}
	// Under relevance the FTS rank becomes the first sort key; under time
	// order it is not selected, so it is never computed.
	rank, keys := "", sessionKeys+", h.turn, h.seq"
	if plan.relevance {
		rank, keys = ", f.rank AS rank", "h.rank, "+keys
	}
	var parts []string
	if len(kinds) > 0 {
		parts = append(parts, `SELECT i.id AS rid, i.agent AS agent, i.session AS session, i.turn AS turn, i.seq AS seq, i.kind AS kind`+rank+`
			FROM items_fts f JOIN items i ON i.id=f.rowid WHERE items_fts MATCH ? AND i.kind IN (`+marks(len(kinds))+`)`)
		plan.args = append(append(plan.args, match), kinds...)
	}
	if wantTitle {
		parts = append(parts, `SELECT t.id, t.agent, t.session, -1, -1, NULL`+rank+`
			FROM titles_fts f JOIN titles t ON t.id=f.rowid WHERE titles_fts MATCH ?`)
		plan.args = append(plan.args, match)
	}
	if len(parts) == 0 {
		return plan, false, nil
	}
	where, wargs := sessionWhere(q.Filter)
	plan.args = append(plan.args, wargs...)
	if after != nil {
		pos := after.args()
		where += " AND (" + keys + ") > (" + marks(len(pos)) + ")"
		plan.args = append(plan.args, pos...)
	}
	cols := "h.rid, h.agent, h.session, h.turn, h.seq, h.kind, " + sessionKeyCols
	if plan.relevance {
		cols += ", h.rank"
	}
	plan.query = "WITH h AS (" + strings.Join(parts, " UNION ALL ") + ") SELECT " + cols + `
		FROM h JOIN sessions s ON s.agent=h.agent AND s.native_id=h.session
		WHERE ` + where + " ORDER BY " + keys + " LIMIT ?"
	plan.args = append(plan.args, plan.limit+1)
	return plan, true, nil
}

// hitRow is a hit of the page and the id of the row holding its text.
type hitRow struct {
	rid int64
	hit store.SearchHit
}

func (h hitRow) isTitle() bool { return h.hit.TurnSeq == nil }

// run reads one page; next is the position of its last hit when more follow.
func (p searchPlan) run(ctx context.Context, tx *sql.Tx) (rows []hitRow, next *hitPos, err error) {
	var last hitPos
	err = each(ctx, tx, p.query, p.args, func(r *sql.Rows) error {
		if len(rows) == p.limit {
			next = &last
			return errStop
		}
		var x hitRow
		var pos hitPos
		var agent string
		var kind sql.Null[string]
		var rank float64
		dest := []any{&x.rid, &agent, &x.hit.Session.NativeID, &pos.Turn, &pos.Seq, &kind, &pos.Session.Unknown, &pos.Session.At}
		if p.relevance {
			dest, pos.Rank = append(dest, &rank), &rank
		}
		if err := r.Scan(dest...); err != nil {
			return err
		}
		x.hit.Session.Agent = model.Agent(agent)
		pos.Session.Agent, pos.Session.ID = agent, x.hit.Session.NativeID
		if kind.Valid {
			turn, seq := int(pos.Turn), int(pos.Seq)
			x.hit.Field, x.hit.TurnSeq, x.hit.ItemSeq = store.FieldOf(model.ItemKind(kind.V)), &turn, &seq
		} else {
			x.hit.Field = store.FieldTitle
		}
		rows, last = append(rows, x), pos
		return nil
	})
	return rows, next, err
}

// withSnippets reads the text of each hit, one query per table, and returns
// the hits with their snippets. Each full text is discarded before reading
// the next row, so a page never retains all of its source texts.
func withSnippets(ctx context.Context, tx *sql.Tx, rows []hitRow, groups []textindex.Group) ([]store.SearchHit, error) {
	type key struct {
		title bool
		id    int64
	}
	hits := make([]store.SearchHit, len(rows))
	positions := make(map[key]int, len(rows))
	for i, x := range rows {
		hits[i] = x.hit
		positions[key{x.isTitle(), x.rid}] = i
	}
	for _, table := range []struct {
		title bool
		query string
	}{{false, "SELECT id, text FROM items WHERE id IN "}, {true, "SELECT id, title FROM titles WHERE id IN "}} {
		var ids []any
		for _, x := range rows {
			if x.isTitle() == table.title {
				ids = append(ids, x.rid)
			}
		}
		if len(ids) == 0 {
			continue
		}
		if err := each(ctx, tx, table.query+"("+marks(len(ids))+")", ids, func(r *sql.Rows) error {
			var id int64
			var text sql.Null[string]
			if err := r.Scan(&id, &text); err != nil {
				return err
			}
			hits[positions[key{table.title, id}]].Snippet = textindex.Snippet(text.V, groups, store.SnippetRunes)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return hits, nil
}
