package sqlite

import (
	"context"
	"database/sql"
	"math"
	"strings"

	"asx/internal/model"
	"asx/internal/store"
)

// itemPos is a (turn, item seq) position; see store.ItemPage.
type itemPos struct {
	Turn int64 `json:"t"`
	Seq  int64 `json:"s"`
}

// ListItems reads rows one at a time and stops as soon as the page is full,
// so neither Limit nor MaxItemPageBytes is exceeded by more than the one
// item that shows the page is full.
func (s *database) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	from := itemPos{int64(q.FromTurn), math.MinInt64} // exclusive
	if q.Cursor != "" {
		if err := store.DecodeCursor(q, q.Cursor, &from); err != nil {
			return store.ItemPage{}, err
		}
	}
	tx, err := s.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return store.ItemPage{}, err
	}
	defer tx.Rollback()
	k := q.Session
	var out store.ItemPage
	to := itemPos{math.MaxInt64, math.MaxInt64} // inclusive; the end unless the page is full
	limit, size := store.PageSize(q.Limit), 0
	where := "agent=? AND session=? AND (turn, seq) > (?, ?)"
	args := []any{k.Agent, k.NativeID, from.Turn, from.Seq}
	if len(q.Kinds) > 0 {
		where += " AND kind IN (" + marks(len(q.Kinds)) + ")"
		for _, kind := range q.Kinds {
			args = append(args, string(kind))
		}
	}
	args = append(args, limit+1)
	if err = each(ctx, tx, "SELECT "+itemCols+" FROM items WHERE "+where+" ORDER BY turn, seq LIMIT ?",
		args, func(r *sql.Rows) error {
			v, err := scanItem(r, k)
			if err != nil {
				return err
			}
			n := 0
			if v.Text != nil {
				n = len(*v.Text)
			}
			if len(out.Items) == limit || (len(out.Items) > 0 && size+n > store.MaxItemPageBytes) {
				last := out.Items[len(out.Items)-1]
				to = itemPos{int64(last.TurnSeq), int64(last.Seq)}
				out.Next = store.EncodeCursor(q, to)
				return errStop
			}
			size += n
			out.Items = append(out.Items, v)
			return nil
		}); err != nil {
		return store.ItemPage{}, err
	}
	toolWhere := ""
	var toolArgs []any
	if len(q.Kinds) > 0 {
		if len(out.Items) == 0 {
			return out, tx.Commit()
		}
		var positions []string
		for _, item := range out.Items {
			positions = append(positions, "(?, ?)")
			toolArgs = append(toolArgs, item.TurnSeq, item.Seq)
		}
		toolWhere = " AND (turn, item_seq) IN (" + strings.Join(positions, ",") + ")"
	}
	if out.ToolCalls, err = collect(ctx, tx, "SELECT "+toolCols+` FROM tool_calls
		WHERE agent=? AND session=? AND (turn, item_seq) > (?, ?) AND (turn, item_seq) <= (?, ?) `+toolWhere+` ORDER BY turn, item_seq`,
		append([]any{k.Agent, k.NativeID, from.Turn, from.Seq, to.Turn, to.Seq}, toolArgs...),
		func(r scanner) (model.ToolCall, error) { return scanToolCall(r, k) }); err != nil {
		return store.ItemPage{}, err
	}
	return out, tx.Commit()
}
