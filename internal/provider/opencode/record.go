package opencode

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	_ "modernc.org/sqlite"
)

type sessionRow struct {
	id, directory, version string
	parent, title          sql.NullString
	created, active        int64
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

const sessionQuery = `SELECT s.id, s.directory, s.version, s.parent_id, s.title, s.time_created,
	max(s.time_created,
		coalesce((SELECT max(m.time_updated) FROM session_message m WHERE m.session_id = s.id), 0),
		coalesce((SELECT max(p.time_updated) FROM session_part p WHERE p.session_id = s.id), 0))
	FROM session_v2 s WHERE s.id = ?`

func scanSession(row scanner) (sessionRow, error) {
	var s sessionRow
	err := row.Scan(&s.id, &s.directory, &s.version, &s.parent, &s.title, &s.created, &s.active)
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

type file struct {
	Data   string `json:"data"`
	URI    string `json:"uri"`
	Mime   string `json:"mime"`
	Name   string `json:"name"`
	Source struct {
		Type string `json:"type"`
	} `json:"source"`
}

type attached struct {
	Name string `json:"name"`
	Mime string `json:"mime"`
	Path string `json:"path"`
}

type messageData struct {
	Text     *string `json:"text"`
	Files    []file  `json:"files"`
	Metadata struct {
		Attachments []attached `json:"attachments"`
	} `json:"metadata"`
	Content []text `json:"content"`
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

var errNoSnapshots = errors.New("opencode: no snapshot directory")

func (p *Provider) query(ctx context.Context, fn func(*sql.DB) error) error {
	if p.snaps == nil {
		return errNoSnapshots
	}
	files, release, err := p.snaps.Acquire(ctx, []string{p.db, p.db + "-wal"})
	if err != nil {
		return err
	}
	defer release()
	u := url.URL{Scheme: "file", Path: files[0]}
	q := u.Query()
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	err = fn(db)
	return errors.Join(err, db.Close())
}

const unitQuery = `SELECT s.id, s.time_updated,
	(SELECT count(*) || ':' || coalesce(max(m.time_updated), 0) || ':' || coalesce(sum(m.time_updated - m.time_created), 0) FROM session_message m WHERE m.session_id = s.id),
	(SELECT count(*) || ':' || coalesce(max(p.time_updated), 0) || ':' || coalesce(sum(p.time_updated - p.time_created), 0) FROM session_part p WHERE p.session_id = s.id),
	max(s.time_updated,
		coalesce((SELECT max(m.time_updated) FROM session_message m WHERE m.session_id = s.id), 0),
		coalesce((SELECT max(p.time_updated) FROM session_part p WHERE p.session_id = s.id), 0))
	FROM session_v2 s`

type scanner interface{ Scan(dest ...any) error }

func (p *Provider) scanUnit(row scanner) (provider.Unit, error) {
	var id, messages, parts string
	var updated, latest int64
	if err := row.Scan(&id, &updated, &messages, &parts, &latest); err != nil {
		return provider.Unit{}, err
	}
	return provider.Unit{
		Ref:         model.SourceRef{Agent: Agent, Path: p.db, Unit: id},
		Mode:        provider.Replace,
		Fingerprint: model.Fingerprint(strconv.FormatInt(updated, 10) + "/" + messages + "/" + parts),
		Modified:    time.UnixMilli(latest).UTC(),
	}, nil
}
