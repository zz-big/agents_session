package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"

	"asx/internal/model"
	"asx/internal/store"
)

type itemPos struct {
	Turn int64 `json:"t"`
	Seq  int64 `json:"s"`
}

func (s *database) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	from := itemPos{int64(q.FromTurn), math.MinInt64}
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
	to := itemPos{math.MaxInt64, math.MaxInt64}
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
	if len(out.Items) == 0 {
		return out, tx.Commit()
	}
	var positions []string
	var attachArgs []any
	for _, item := range out.Items {
		positions = append(positions, "(?, ?)")
		attachArgs = append(attachArgs, item.TurnSeq, item.Seq)
	}
	if out.Attachments, err = collect(ctx, tx, `SELECT turn, item_seq, idx, kind, name, media_type, bytes, data IS NOT NULL FROM attachments
		WHERE agent=? AND session=? AND (turn, item_seq) IN (`+strings.Join(positions, ",")+`) ORDER BY turn, item_seq, idx`,
		append([]any{k.Agent, k.NativeID}, attachArgs...),
		func(r scanner) (store.AttachmentRef, error) {
			v := store.AttachmentRef{Key: store.AttachmentKey{Session: k}}
			var name sql.NullString
			if err := r.Scan(&v.Key.TurnSeq, &v.Key.ItemSeq, &v.Key.Index, &v.Kind, &name, &v.MediaType, &v.Bytes, &v.Stored); err != nil {
				return v, err
			}
			if name.Valid {
				v.Name = &name.String
			}
			return v, nil
		}); err != nil {
		return store.ItemPage{}, err
	}
	return out, tx.Commit()
}

func (s *database) GetAttachment(ctx context.Context, key store.AttachmentKey) (model.Attachment, error) {
	v := model.Attachment{Session: key.Session, TurnSeq: key.TurnSeq, ItemSeq: key.ItemSeq, Index: key.Index}
	var name sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT kind, name, media_type, bytes, data FROM attachments
		WHERE agent=? AND session=? AND turn=? AND item_seq=? AND idx=?`,
		key.Session.Agent, key.Session.NativeID, key.TurnSeq, key.ItemSeq, key.Index).Scan(&v.Kind, &name, &v.MediaType, &v.Bytes, &v.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return v, fmt.Errorf("sqlite: attachment %v: %w", key, store.ErrNotFound)
	}
	if err != nil {
		return v, err
	}
	if name.Valid {
		v.Name = &name.String
	}
	return v, nil
}
