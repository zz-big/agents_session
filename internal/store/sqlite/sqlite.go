// Package sqlite implements store on SQLite (WAL, FTS5 trigram).
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"time"

	"asx/internal/model"
	"asx/internal/store"
	_ "modernc.org/sqlite"
)

type Mode int

const (
	ReadWrite Mode = iota
	ReadOnly
)
const schemaVersion = 1

type database struct{ db *sql.DB }

var _ store.Store = (*database)(nil)

// Open creates and upgrades the schema in ReadWrite mode only.
func Open(path string, mode Mode) (store.Store, error) {
	if mode != ReadWrite && mode != ReadOnly {
		return nil, fmt.Errorf("sqlite: invalid mode %d", mode)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: abs}
	q := u.Query()
	if mode == ReadOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Set("mode", "rwc")
		q.Add("_pragma", "journal_mode(WAL)")
	}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &database{db: db}
	if err = db.Ping(); err == nil && mode == ReadWrite {
		err = s.initialize()
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	return s, nil
}

func (s *database) initialize() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version == schemaVersion {
		return tx.Commit()
	}
	for _, name := range []string{"items_fts", "records", "sources"} {
		if _, err = tx.Exec("DROP TABLE IF EXISTS " + name); err != nil {
			return err
		}
	}
	// JSON preserves nullable model fields. Explicit identity and ownership columns
	// keep replacement, source resets and detail reads independent of the encoding.
	_, err = tx.Exec(`CREATE TABLE sources(agent TEXT NOT NULL,path TEXT NOT NULL,data BLOB NOT NULL,PRIMARY KEY(agent,path));
 CREATE TABLE records(kind TEXT NOT NULL,agent TEXT NOT NULL,session TEXT NOT NULL,turn INTEGER NOT NULL,seq INTEGER NOT NULL,key TEXT NOT NULL,source_agent TEXT NOT NULL,source_path TEXT NOT NULL,data BLOB NOT NULL,PRIMARY KEY(kind,agent,session,turn,seq,key));
 CREATE INDEX records_session ON records(agent,session,kind,turn,seq,key);
 CREATE INDEX records_source ON records(source_agent,source_path);
 CREATE VIRTUAL TABLE items_fts USING fts5(text,tokenize='trigram');`)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *database) Close() error   { return s.db.Close() }
func encode(v any) ([]byte, error) { return json.Marshal(v) }
func putState(ctx context.Context, tx *sql.Tx, st store.SourceState) error {
	b, err := encode(st)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO sources VALUES(?,?,?)", st.Ref.Agent, st.Ref.Path, b)
	return err
}
func (s *database) Apply(ctx context.Context, st store.SourceState, b model.Batch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	put := func(kind string, k model.SessionKey, t, n int, key string, v any) error {
		data, err := encode(v)
		if err != nil {
			return err
		}
		query := "INSERT INTO records VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(kind,agent,session,turn,seq,key) DO UPDATE SET source_agent=excluded.source_agent,source_path=excluded.source_path,data=excluded.data"
		if kind == "diagnostic" {
			query = "INSERT OR IGNORE INTO records VALUES(?,?,?,?,?,?,?,?,?)"
		}
		_, err = tx.ExecContext(ctx, query, kind, k.Agent, k.NativeID, t, n, key, st.Ref.Agent, st.Ref.Path, data)
		return err
	}
	for _, v := range b.Sessions {
		v.StartedAt = utcMillis(v.StartedAt)
		v.LastActiveAt = utcMillis(v.LastActiveAt)
		if err = put("session", v.Key, 0, 0, "", v); err != nil {
			return err
		}
	}
	for _, v := range b.Turns {
		v.StartedAt = utcMillis(v.StartedAt)
		v.EndedAt = utcMillis(v.EndedAt)
		if err = put("turn", v.Session, v.Seq, 0, "", v); err != nil {
			return err
		}
	}
	for _, v := range b.Items {
		v.At = utcMillis(v.At)
		if err = put("item", v.Session, v.TurnSeq, v.Seq, "", v); err != nil {
			return err
		}
		var id int64
		if err = tx.QueryRowContext(ctx, "SELECT rowid FROM records WHERE kind='item' AND agent=? AND session=? AND turn=? AND seq=?", v.Session.Agent, v.Session.NativeID, v.TurnSeq, v.Seq).Scan(&id); err != nil {
			return err
		}
		// UPSERT preserves rowid, keeping the FTS identity stable on replacement.
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO items_fts(rowid,text) VALUES(?,?)", id, v.Text); err != nil {
			return err
		}
	}
	for _, v := range b.ToolCalls {
		if err = put("tool", v.Session, v.TurnSeq, v.ItemSeq, "", v); err != nil {
			return err
		}
	}
	for _, v := range b.Usage {
		if err = put("usage", v.Session, 0, 0, v.Key, v); err != nil {
			return err
		}
	}
	for _, v := range b.Diagnostics {
		v.Source = st.Ref
		v.At = v.At.UTC().Truncate(time.Millisecond)
		if err = put("diagnostic", model.SessionKey{Agent: st.Ref.Agent, NativeID: st.Ref.Path}, 0, 0, v.Key, v); err != nil {
			return err
		}
	}
	st.LastError = nil
	if err = putState(ctx, tx, st); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *database) ResetSource(ctx context.Context, ref model.SourceRef) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM items_fts WHERE rowid IN (SELECT rowid FROM records WHERE kind='item' AND source_agent=? AND source_path=?)", ref.Agent, ref.Path); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM records WHERE source_agent=? AND source_path=?", ref.Agent, ref.Path); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sources WHERE agent=? AND path=?", ref.Agent, ref.Path); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *database) MarkSourceError(ctx context.Context, ref model.SourceRef, msg string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st := store.SourceState{Ref: ref}
	var data []byte
	err = tx.QueryRowContext(ctx, "SELECT data FROM sources WHERE agent=? AND path=?", ref.Agent, ref.Path).Scan(&data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		if err = json.Unmarshal(data, &st); err != nil {
			return err
		}
	}
	st.LastError = &msg
	if err = putState(ctx, tx, st); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *database) SourceState(ctx context.Context, ref model.SourceRef) (store.SourceState, bool, error) {
	var st store.SourceState
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT data FROM sources WHERE agent=? AND path=?", ref.Agent, ref.Path).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	err = json.Unmarshal(data, &st)
	return st, err == nil, err
}
func readRows[T any](ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var data []byte
		var v T
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *database) ListSources(ctx context.Context) ([]store.SourceState, error) {
	return readRows[store.SourceState](ctx, s.db, "SELECT data FROM sources ORDER BY path,agent")
}
func (s *database) ListSessions(ctx context.Context, f store.SessionFilter) ([]store.SessionSummary, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	sessions, err := readRows[model.Session](ctx, tx, "SELECT data FROM records WHERE kind='session'")
	if err != nil {
		return nil, err
	}
	var out []store.SessionSummary
	for _, v := range sessions {
		if !matches(v, f) {
			continue
		}
		var n int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM records WHERE kind='turn' AND agent=? AND session=?", v.Key.Agent, v.Key.NativeID).Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, store.SessionSummary{Session: v, TurnCount: n})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Session, out[j].Session
		if a.LastActiveAt != nil && b.LastActiveAt != nil && !a.LastActiveAt.Equal(*b.LastActiveAt) {
			return a.LastActiveAt.After(*b.LastActiveAt)
		}
		if (a.LastActiveAt == nil) != (b.LastActiveAt == nil) {
			return a.LastActiveAt != nil
		}
		if a.Key.Agent != b.Key.Agent {
			return a.Key.Agent < b.Key.Agent
		}
		return a.Key.NativeID < b.Key.NativeID
	})
	if f.Offset > 0 {
		out = out[min(f.Offset, len(out)):]
	}
	if f.Limit > 0 {
		out = out[:min(f.Limit, len(out))]
	}
	return out, tx.Commit()
}
func matches(v model.Session, f store.SessionFilter) bool {
	if len(f.Agents) > 0 {
		ok := false
		for _, a := range f.Agents {
			ok = ok || a == v.Key.Agent
		}
		if !ok {
			return false
		}
	}
	if f.Repo != nil && (v.Repo == nil || *v.Repo != *f.Repo) {
		return false
	}
	return (f.Since == nil || v.LastActiveAt != nil && !v.LastActiveAt.Before(*f.Since)) && (f.Until == nil || v.LastActiveAt != nil && v.LastActiveAt.Before(*f.Until))
}
func (s *database) GetSession(ctx context.Context, k model.SessionKey) (store.SessionDetail, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return store.SessionDetail{}, err
	}
	defer tx.Rollback()
	var d store.SessionDetail
	sessions, err := readRows[model.Session](ctx, tx, "SELECT data FROM records WHERE kind='session' AND agent=? AND session=?", k.Agent, k.NativeID)
	if err != nil {
		return d, err
	}
	if len(sessions) == 0 {
		return d, fmt.Errorf("sqlite: session %v: %w", k, store.ErrNotFound)
	}
	d.Session = sessions[0]
	query := "SELECT data FROM records WHERE kind=? AND agent=? AND session=? ORDER BY turn,seq,key"
	if d.Turns, err = readRows[model.Turn](ctx, tx, query, "turn", k.Agent, k.NativeID); err != nil {
		return d, err
	}
	if d.Items, err = readRows[model.Item](ctx, tx, query, "item", k.Agent, k.NativeID); err != nil {
		return d, err
	}
	if d.ToolCalls, err = readRows[model.ToolCall](ctx, tx, query, "tool", k.Agent, k.NativeID); err != nil {
		return d, err
	}
	if d.Usage, err = readRows[model.Usage](ctx, tx, query, "usage", k.Agent, k.NativeID); err != nil {
		return d, err
	}
	sort.Slice(d.Usage, func(i, j int) bool {
		a, b := d.Usage[i], d.Usage[j]
		if a.TurnSeq != b.TurnSeq {
			return a.TurnSeq < b.TurnSeq
		}
		return a.Key < b.Key
	})
	return d, tx.Commit()
}
func (s *database) Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error) {
	out, err := readRows[model.Diagnostic](ctx, s.db, "SELECT data FROM records WHERE kind='diagnostic'")
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.At.Equal(b.At) {
			return a.At.After(b.At)
		}
		if a.Source.Path != b.Source.Path {
			return a.Source.Path < b.Source.Path
		}
		return a.Key < b.Key
	})
	if limit > 0 {
		out = out[:min(limit, len(out))]
	}
	return out, nil
}
func (s *database) Search(context.Context, store.SearchQuery) ([]store.SearchHit, error) {
	return nil, fmt.Errorf("sqlite: search: %w", errors.ErrUnsupported)
}
func (s *database) Stats(context.Context, store.StatsQuery) ([]store.StatsRow, error) {
	return nil, fmt.Errorf("sqlite: stats: %w", errors.ErrUnsupported)
}

// Source fingerprints retain filesystem precision; model timestamps use UTC milliseconds.
func utcMillis(v *time.Time) *time.Time {
	if v == nil {
		return nil
	}
	t := v.UTC().Truncate(time.Millisecond)
	return &t
}
