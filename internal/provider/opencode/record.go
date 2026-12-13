package opencode

import (
	"context"
	"database/sql"
	"encoding/json"
)

type sessionRow struct {
	id, directory, version string
	parent, title          sql.NullString
	created, updated       int64
}

type messageRow struct {
	id, kind string
	created  int64
	data     string
}

type partRow struct {
	messageID string
	ordinal   int
	kind      string
	callID    sql.NullString
	data      string
}

type record struct {
	session  sessionRow
	messages []messageRow
	parts    []partRow
}

const sessionQuery = `SELECT id, directory, version, parent_id, title, time_created, time_updated FROM session_v2 WHERE id = ?`

func scanSession(row scanner) (sessionRow, error) {
	var s sessionRow
	err := row.Scan(&s.id, &s.directory, &s.version, &s.parent, &s.title, &s.created, &s.updated)
	return s, err
}

func readSession(ctx context.Context, db *sql.DB, id string) (sessionRow, error) {
	return scanSession(db.QueryRowContext(ctx, sessionQuery, id))
}

func readRecord(ctx context.Context, db *sql.DB, id string) (record, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return record{}, err
	}
	defer tx.Rollback()
	var r record
	if r.session, err = scanSession(tx.QueryRowContext(ctx, sessionQuery, id)); err != nil {
		return record{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, type, time_created, data FROM session_message WHERE session_id = ? ORDER BY seq, id`, id)
	if err != nil {
		return record{}, err
	}
	for rows.Next() {
		var m messageRow
		if err := rows.Scan(&m.id, &m.kind, &m.created, &m.data); err != nil {
			rows.Close()
			return record{}, err
		}
		r.messages = append(r.messages, m)
	}
	if err := closeRows(rows); err != nil {
		return record{}, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT message_id, ordinal, type, call_id, data FROM session_part WHERE session_id = ? ORDER BY message_id, ordinal`, id)
	if err != nil {
		return record{}, err
	}
	for rows.Next() {
		var p partRow
		if err := rows.Scan(&p.messageID, &p.ordinal, &p.kind, &p.callID, &p.data); err != nil {
			rows.Close()
			return record{}, err
		}
		r.parts = append(r.parts, p)
	}
	return r, closeRows(rows)
}

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	return err
}

type text struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type messageData struct {
	Text    *string `json:"text"`
	Content []text  `json:"content"`
	Model   *struct {
		ID string `json:"id"`
	} `json:"model"`
	Tokens *struct {
		Input  *int64 `json:"input"`
		Output *int64 `json:"output"`
		Cache  *struct {
			Read  *int64 `json:"read"`
			Write *int64 `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
	Outcome string `json:"outcome"`
}

type partData struct {
	Text   string `json:"text"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Native struct {
		ReasoningEncryptedContent string `json:"reasoningEncryptedContent"`
	} `json:"native"`
	State *struct {
		Status  string          `json:"status"`
		Input   json.RawMessage `json:"input"`
		Content []text          `json:"content"`
	} `json:"state"`
	Time struct {
		Created *int64 `json:"created"`
	} `json:"time"`
}
