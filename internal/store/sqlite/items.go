package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"asx/internal/model"
	"asx/internal/store"
)

type itemPos struct {
	Turn int64 `json:"t"`
	Seq  int64 `json:"s"`
}

func (s *database) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	lo, hi := itemPos{int64(q.FromTurn), math.MinInt64}, itemPos{math.MaxInt64, math.MaxInt64}
	if q.BeforeTurn != nil {
		hi = itemPos{int64(*q.BeforeTurn), math.MinInt64}
	}
	if q.Cursor != "" {
		var at itemPos
		if err := store.DecodeCursor(q, q.Cursor, &at); err != nil {
			return store.ItemPage{}, err
		}
		if q.Backward {
			hi = at
		} else {
			lo = at
		}
	}
	tx, err := s.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return store.ItemPage{}, err
	}
	defer tx.Rollback()
	k := q.Session
	var out store.ItemPage
	limit, size := store.PageSize(q.Limit), 0
	where := "agent=? AND session=? AND (turn, seq) > (?, ?) AND (turn, seq) < (?, ?)"
	args := []any{k.Agent, k.NativeID, lo.Turn, lo.Seq, hi.Turn, hi.Seq}
	if len(q.Kinds) > 0 {
		where += " AND kind IN (" + marks(len(q.Kinds)) + ")"
		for _, kind := range q.Kinds {
			args = append(args, string(kind))
		}
	}
	order := "turn, seq"
	if q.Backward {
		order = "turn DESC, seq DESC"
	}
	toolLo, toolHi := "(turn, item_seq) > (?, ?)", "(turn, item_seq) < (?, ?)"
	args = append(args, limit+1)
	if err = each(ctx, tx, "SELECT "+itemCols+" FROM items WHERE "+where+" ORDER BY "+order+" LIMIT ?",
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
				edge := itemPos{int64(last.TurnSeq), int64(last.Seq)}
				out.Next = store.EncodeCursor(q, edge)
				if q.Backward {
					lo, toolLo = edge, "(turn, item_seq) >= (?, ?)"
				} else {
					hi, toolHi = edge, "(turn, item_seq) <= (?, ?)"
				}
				return errStop
			}
			size += n
			out.Items = append(out.Items, v)
			return nil
		}); err != nil {
		return store.ItemPage{}, err
	}
	if q.Backward {
		slices.Reverse(out.Items)
	}
	if len(q.Kinds) > 0 && len(out.Items) == 0 {
		return out, tx.Commit()
	}
	positions, positionArgs := itemPositions(out.Items)
	toolWhere := ""
	var toolArgs []any
	if len(q.Kinds) > 0 {
		toolWhere, toolArgs = " AND (turn, item_seq) IN ("+positions+")", positionArgs
	}
	if out.ToolCalls, err = collect(ctx, tx, "SELECT "+toolCols+` FROM tool_calls
		WHERE agent=? AND session=? AND `+toolLo+` AND `+toolHi+toolWhere+` ORDER BY turn, item_seq`,
		append([]any{k.Agent, k.NativeID, lo.Turn, lo.Seq, hi.Turn, hi.Seq}, toolArgs...),
		func(r scanner) (model.ToolCall, error) { return scanToolCall(r, k) }); err != nil {
		return store.ItemPage{}, err
	}
	if len(out.Items) == 0 {
		return out, tx.Commit()
	}
	if out.Attachments, err = collect(ctx, tx, `SELECT turn, item_seq, idx, kind, name, media_type, bytes, data IS NOT NULL, path FROM attachments
		WHERE agent=? AND session=? AND (turn, item_seq) IN (`+positions+`) ORDER BY turn, item_seq, idx`,
		append([]any{k.Agent, k.NativeID}, positionArgs...),
		func(r scanner) (store.AttachmentRef, error) {
			v := store.AttachmentRef{Key: store.AttachmentKey{Session: k}}
			var name, path sql.Null[string]
			err := r.Scan(&v.Key.TurnSeq, &v.Key.ItemSeq, &v.Key.Index, &v.Kind, &name, &v.MediaType, &v.Bytes, &v.Stored, &path)
			v.Name, v.Path = fromNull(name), fromNull(path)
			return v, err
		}); err != nil {
		return store.ItemPage{}, err
	}
	return out, tx.Commit()
}

func (s *database) GetAttachment(ctx context.Context, key store.AttachmentKey) (model.Attachment, error) {
	v := model.Attachment{Session: key.Session, TurnSeq: key.TurnSeq, ItemSeq: key.ItemSeq, Index: key.Index}
	var name, path sql.Null[string]
	err := s.r.QueryRowContext(ctx, `SELECT kind, name, media_type, bytes, data, path FROM attachments
		WHERE agent=? AND session=? AND turn=? AND item_seq=? AND idx=?`,
		key.Session.Agent, key.Session.NativeID, key.TurnSeq, key.ItemSeq, key.Index).Scan(&v.Kind, &name, &v.MediaType, &v.Bytes, &v.Data, &path)
	if errors.Is(err, sql.ErrNoRows) {
		return v, fmt.Errorf("sqlite: attachment %v: %w", key, store.ErrNotFound)
	}
	v.Name, v.Path = fromNull(name), fromNull(path)
	return v, err
}

func itemPositions(items []model.Item) (string, []any) {
	marks := make([]string, len(items))
	args := make([]any, 0, 2*len(items))
	for i, item := range items {
		marks[i] = "(?, ?)"
		args = append(args, item.TurnSeq, item.Seq)
	}
	return strings.Join(marks, ","), args
}
