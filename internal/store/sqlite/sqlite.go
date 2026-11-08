// Package sqlite implements store on SQLite (WAL, contentless FTS5).
//
// Every model record has its own table with real columns, so filtering,
// ordering and paging run in SQL. Rows record the integer id of the source
// that produced them; ResetSource deletes by that id. Search indexes are
// contentless FTS5 tables over textindex tokens: the original text is stored
// once, in the record table, and the index keeps only postings.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/textindex"
	_ "modernc.org/sqlite"
)

type Mode int

const (
	ReadWrite Mode = iota
	ReadOnly
)

const schemaVersion = 1

// toolResultIndexBytes bounds how much of a tool result is indexed: tool output
// is most of the text and rarely what people search for. The full stored text
// is still returned by GetSession.
const toolResultIndexBytes = 2 << 10

const snippetWidth = 120

const schema = `
CREATE TABLE sources(
  id INTEGER PRIMARY KEY, agent TEXT NOT NULL, path TEXT NOT NULL,
  size INTEGER NOT NULL DEFAULT 0, mtime_ns INTEGER NOT NULL DEFAULT 0,
  cursor BLOB, parser_version INTEGER NOT NULL DEFAULT 0, last_error TEXT,
  UNIQUE(agent, path));
CREATE TABLE sessions(
  agent TEXT NOT NULL, native_id TEXT NOT NULL, source_id INTEGER NOT NULL,
  parent_id TEXT, cwd TEXT, repo TEXT, repo_id TEXT, branch TEXT, agent_version TEXT,
  started_at INTEGER, last_active_at INTEGER,
  PRIMARY KEY(agent, native_id));
CREATE INDEX sessions_recent ON sessions(last_active_at DESC);
CREATE INDEX sessions_source ON sessions(source_id);
CREATE TABLE turns(
  agent TEXT NOT NULL, session TEXT NOT NULL, seq INTEGER NOT NULL, source_id INTEGER NOT NULL,
  native_id TEXT, started_at INTEGER, ended_at INTEGER, end_state TEXT NOT NULL, model TEXT,
  PRIMARY KEY(agent, session, seq));
CREATE INDEX turns_source ON turns(source_id);
CREATE TABLE items(
  id INTEGER PRIMARY KEY, agent TEXT NOT NULL, session TEXT NOT NULL, turn INTEGER NOT NULL,
  seq INTEGER NOT NULL, source_id INTEGER NOT NULL, kind TEXT NOT NULL, field TEXT NOT NULL,
  text TEXT, bytes INTEGER NOT NULL, at INTEGER,
  UNIQUE(agent, session, turn, seq));
CREATE INDEX items_source ON items(source_id);
CREATE TABLE tool_calls(
  agent TEXT NOT NULL, session TEXT NOT NULL, turn INTEGER NOT NULL, item_seq INTEGER NOT NULL,
  source_id INTEGER NOT NULL, native_id TEXT, name TEXT NOT NULL, arg_summary TEXT,
  result_item_seq INTEGER, ok INTEGER, duration_ns INTEGER,
  PRIMARY KEY(agent, session, turn, item_seq));
CREATE INDEX tool_calls_source ON tool_calls(source_id);
CREATE TABLE usage(
  agent TEXT NOT NULL, session TEXT NOT NULL, key TEXT NOT NULL, turn INTEGER NOT NULL,
  source_id INTEGER NOT NULL, input INTEGER, output INTEGER, cache_read INTEGER,
  cache_write INTEGER, cost_usd REAL,
  PRIMARY KEY(agent, session, key));
CREATE INDEX usage_turn ON usage(agent, session, turn);
CREATE INDEX usage_source ON usage(source_id);
CREATE TABLE titles(
  id INTEGER PRIMARY KEY, agent TEXT NOT NULL, session TEXT NOT NULL, source_id INTEGER NOT NULL,
  title TEXT NOT NULL, updated_at INTEGER,
  UNIQUE(agent, session));
CREATE INDEX titles_source ON titles(source_id);
CREATE TABLE diagnostics(
  source_id INTEGER NOT NULL, key TEXT NOT NULL, message TEXT NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(source_id, key));
CREATE VIRTUAL TABLE items_fts USING fts5(tokens, content='', contentless_delete=1, tokenize='unicode61 remove_diacritics 0');
CREATE VIRTUAL TABLE titles_fts USING fts5(tokens, content='', contentless_delete=1, tokenize='unicode61 remove_diacritics 0');
`

type database struct{ db *sql.DB }

var _ store.Store = (*database)(nil)

// Open creates the schema in ReadWrite mode; a schema of another version is
// dropped and recreated, since every row is derived from agent files.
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
	var tables int
	if err = tx.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table'").Scan(&tables); err != nil {
		return err
	}
	if version == schemaVersion && tables > 0 {
		return tx.Commit()
	}
	if err = dropAll(tx); err != nil {
		return err
	}
	if _, err = tx.Exec(schema); err != nil {
		return err
	}
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// dropAll removes every table: virtual tables first, which takes their
// shadow tables with them.
func dropAll(tx *sql.Tx) error {
	for _, q := range []string{
		"SELECT name FROM sqlite_master WHERE type='table' AND sql LIKE 'CREATE VIRTUAL TABLE%'",
		"SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'",
	} {
		names, err := columnOf(tx, q)
		if err != nil {
			return err
		}
		for _, n := range names {
			if _, err = tx.Exec(`DROP TABLE IF EXISTS "` + strings.ReplaceAll(n, `"`, `""`) + `"`); err != nil {
				return err
			}
		}
	}
	return nil
}

func columnOf(tx *sql.Tx, q string) ([]string, error) {
	rows, err := tx.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err = rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *database) Close() error { return s.db.Close() }

// Times are stored as UTC milliseconds; nil stays NULL ("unknown").
func ms(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMilli()
}

func fromMS(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMilli(v.Int64).UTC()
	return &t
}

func str(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func fromStr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func i64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func fromI64(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

// sourceID returns the id of ref's source row, creating it if needed.
func sourceID(ctx context.Context, tx *sql.Tx, ref model.SourceRef) (int64, error) {
	if _, err := tx.ExecContext(ctx, "INSERT INTO sources(agent,path) VALUES(?,?) ON CONFLICT(agent,path) DO NOTHING", ref.Agent, ref.Path); err != nil {
		return 0, err
	}
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM sources WHERE agent=? AND path=?", ref.Agent, ref.Path).Scan(&id)
	return id, err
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
	src, err := sourceID(ctx, tx, st.Ref)
	if err != nil {
		return err
	}
	exec := func(q string, args ...any) error {
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	}
	for _, v := range b.Sessions {
		if err = exec(`INSERT INTO sessions VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,native_id) DO UPDATE SET source_id=excluded.source_id, parent_id=excluded.parent_id,
			cwd=excluded.cwd, repo=excluded.repo, repo_id=excluded.repo_id, branch=excluded.branch,
			agent_version=excluded.agent_version, started_at=excluded.started_at, last_active_at=excluded.last_active_at`,
			v.Key.Agent, v.Key.NativeID, src, str(v.ParentID), str(v.Cwd), str(v.Repo), str(v.RepoID), str(v.Branch),
			str(v.AgentVersion), ms(v.StartedAt), ms(v.LastActiveAt)); err != nil {
			return err
		}
	}
	for _, v := range b.Turns {
		if err = exec(`INSERT INTO turns VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,session,seq) DO UPDATE SET source_id=excluded.source_id, native_id=excluded.native_id,
			started_at=excluded.started_at, ended_at=excluded.ended_at, end_state=excluded.end_state, model=excluded.model`,
			v.Session.Agent, v.Session.NativeID, v.Seq, src, str(v.NativeID), ms(v.StartedAt), ms(v.EndedAt), string(v.End), str(v.Model)); err != nil {
			return err
		}
	}
	for _, v := range b.Items {
		field := store.FieldOf(v.Kind)
		// UPSERT keeps the row id, which is also the FTS rowid.
		var id int64
		if err = tx.QueryRowContext(ctx, `INSERT INTO items(agent,session,turn,seq,source_id,kind,field,text,bytes,at) VALUES(?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,session,turn,seq) DO UPDATE SET source_id=excluded.source_id, kind=excluded.kind,
			field=excluded.field, text=excluded.text, bytes=excluded.bytes, at=excluded.at RETURNING id`,
			v.Session.Agent, v.Session.NativeID, v.TurnSeq, v.Seq, src, string(v.Kind), string(field), str(v.Text), v.Bytes, ms(v.At)).Scan(&id); err != nil {
			return err
		}
		text := ""
		if v.Text != nil {
			text = *v.Text
			if v.Kind == model.ItemToolResult && len(text) > toolResultIndexBytes {
				text = strings.ToValidUTF8(text[:toolResultIndexBytes], "")
			}
		}
		if err = reindex(ctx, tx, "items_fts", id, field != "", text); err != nil {
			return err
		}
	}
	for _, v := range b.ToolCalls {
		var ok any
		if v.OK != nil {
			ok = 0
			if *v.OK {
				ok = 1
			}
		}
		var dur any
		if v.Duration != nil {
			dur = int64(*v.Duration)
		}
		var res any
		if v.ResultItemSeq != nil {
			res = *v.ResultItemSeq
		}
		if err = exec(`INSERT INTO tool_calls VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,session,turn,item_seq) DO UPDATE SET source_id=excluded.source_id, native_id=excluded.native_id,
			name=excluded.name, arg_summary=excluded.arg_summary, result_item_seq=excluded.result_item_seq, ok=excluded.ok,
			duration_ns=excluded.duration_ns`,
			v.Session.Agent, v.Session.NativeID, v.TurnSeq, v.ItemSeq, src, str(v.NativeID), v.Name, str(v.ArgSummary), res, ok, dur); err != nil {
			return err
		}
	}
	for _, v := range b.Usage {
		var cost any
		if v.CostUSD != nil {
			cost = *v.CostUSD
		}
		if err = exec(`INSERT INTO usage VALUES(?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,session,key) DO UPDATE SET turn=excluded.turn, source_id=excluded.source_id, input=excluded.input,
			output=excluded.output, cache_read=excluded.cache_read, cache_write=excluded.cache_write, cost_usd=excluded.cost_usd`,
			v.Session.Agent, v.Session.NativeID, v.Key, v.TurnSeq, src, i64(v.InputTokens), i64(v.OutputTokens),
			i64(v.CacheRead), i64(v.CacheWrite), cost); err != nil {
			return err
		}
	}
	for _, v := range b.Titles {
		var id int64
		if err = tx.QueryRowContext(ctx, `INSERT INTO titles(agent,session,source_id,title,updated_at) VALUES(?,?,?,?,?)
			ON CONFLICT(agent,session) DO UPDATE SET source_id=excluded.source_id, title=excluded.title, updated_at=excluded.updated_at RETURNING id`,
			v.Session.Agent, v.Session.NativeID, src, v.Title, ms(v.UpdatedAt)).Scan(&id); err != nil {
			return err
		}
		if err = reindex(ctx, tx, "titles_fts", id, true, v.Title); err != nil {
			return err
		}
	}
	for _, v := range b.Diagnostics {
		// First-seen time wins: the diagnostic's identity is (source, key).
		if err = exec("INSERT OR IGNORE INTO diagnostics VALUES(?,?,?,?)", src, v.Key, v.Message, v.At.UnixMilli()); err != nil {
			return err
		}
	}
	if err = exec("UPDATE sources SET size=?, mtime_ns=?, cursor=?, parser_version=?, last_error=NULL WHERE id=?",
		st.Fingerprint.Size, st.Fingerprint.ModTime.UnixNano(), []byte(st.Cursor), st.ParserVersion, src); err != nil {
		return err
	}
	return tx.Commit()
}

// reindex replaces one row's postings; contentless tables need the explicit delete.
func reindex(ctx context.Context, tx *sql.Tx, table string, id int64, searchable bool, text string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE rowid=?", id); err != nil {
		return err
	}
	tokens := textindex.Index(text)
	if !searchable || tokens == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO "+table+"(rowid,tokens) VALUES(?,?)", id, tokens)
	return err
}

func (s *database) ResetSource(ctx context.Context, ref model.SourceRef) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var src int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM sources WHERE agent=? AND path=?", ref.Agent, ref.Path).Scan(&src)
	if errors.Is(err, sql.ErrNoRows) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	for _, q := range []string{
		"DELETE FROM items_fts WHERE rowid IN (SELECT id FROM items WHERE source_id=?)",
		"DELETE FROM titles_fts WHERE rowid IN (SELECT id FROM titles WHERE source_id=?)",
		"DELETE FROM items WHERE source_id=?",
		"DELETE FROM titles WHERE source_id=?",
		"DELETE FROM sessions WHERE source_id=?",
		"DELETE FROM turns WHERE source_id=?",
		"DELETE FROM tool_calls WHERE source_id=?",
		"DELETE FROM usage WHERE source_id=?",
		"DELETE FROM diagnostics WHERE source_id=?",
		"DELETE FROM sources WHERE id=?",
	} {
		if _, err = tx.ExecContext(ctx, q, src); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *database) MarkSourceError(ctx context.Context, ref model.SourceRef, msg string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = sourceID(ctx, tx, ref); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sources SET last_error=? WHERE agent=? AND path=?", msg, ref.Agent, ref.Path); err != nil {
		return err
	}
	return tx.Commit()
}

const sourceCols = "agent, path, size, mtime_ns, cursor, parser_version, last_error"

func scanSource(row interface{ Scan(...any) error }) (store.SourceState, error) {
	var st store.SourceState
	var agent string
	var mtime int64
	var cursor []byte
	var lastErr sql.NullString
	if err := row.Scan(&agent, &st.Ref.Path, &st.Fingerprint.Size, &mtime, &cursor, &st.ParserVersion, &lastErr); err != nil {
		return st, err
	}
	st.Ref.Agent = model.Agent(agent)
	if mtime != 0 {
		st.Fingerprint.ModTime = time.Unix(0, mtime)
	}
	if cursor != nil {
		st.Cursor = model.Cursor(cursor)
	}
	st.LastError = fromStr(lastErr)
	return st, nil
}

func (s *database) SourceState(ctx context.Context, ref model.SourceRef) (store.SourceState, bool, error) {
	st, err := scanSource(s.db.QueryRowContext(ctx, "SELECT "+sourceCols+" FROM sources WHERE agent=? AND path=?", ref.Agent, ref.Path))
	if errors.Is(err, sql.ErrNoRows) {
		return store.SourceState{}, false, nil
	}
	return st, err == nil, err
}

func (s *database) ListSources(ctx context.Context) ([]store.SourceState, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+sourceCols+" FROM sources ORDER BY path, agent")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []store.SourceState
	for rows.Next() {
		st, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// sessionWhere renders store.SessionFilter over sessions aliased "s".
// Owners, Teams and Scope are server-side and ignored here.
func sessionWhere(f store.SessionFilter) (string, []any) {
	var conds []string
	var args []any
	if len(f.Agents) > 0 {
		conds = append(conds, "s.agent IN ("+marks(len(f.Agents))+")")
		for _, a := range f.Agents {
			args = append(args, string(a))
		}
	}
	if f.RepoID != nil {
		conds, args = append(conds, "s.repo_id = ?"), append(args, *f.RepoID)
	}
	if f.Branch != nil {
		conds, args = append(conds, "s.branch = ?"), append(args, *f.Branch)
	}
	if f.Subagent != nil {
		if *f.Subagent {
			conds = append(conds, "s.parent_id IS NOT NULL")
		} else {
			conds = append(conds, "s.parent_id IS NULL")
		}
	}
	if f.Since != nil {
		conds, args = append(conds, "s.last_active_at >= ?"), append(args, f.Since.UnixMilli())
	}
	if f.Until != nil {
		conds, args = append(conds, "s.last_active_at < ?"), append(args, f.Until.UnixMilli())
	}
	if len(f.Models) > 0 {
		conds = append(conds, "EXISTS (SELECT 1 FROM turns m WHERE m.agent=s.agent AND m.session=s.native_id AND m.model IN ("+marks(len(f.Models))+"))")
		for _, m := range f.Models {
			args = append(args, m)
		}
	}
	if len(conds) == 0 {
		return "1", nil
	}
	return strings.Join(conds, " AND "), args
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// sessionOrder is the order of store.SessionFilter: newest activity first,
// unknown last, then agent and native id.
const sessionOrder = "(s.last_active_at IS NULL), s.last_active_at DESC, s.agent, s.native_id"

const sessionCols = "s.agent, s.native_id, s.parent_id, s.cwd, s.repo, s.repo_id, s.branch, s.agent_version, s.started_at, s.last_active_at"

func scanSession(row interface{ Scan(...any) error }, extra ...any) (model.Session, error) {
	var v model.Session
	var agent string
	var parent, cwd, repo, repoID, branch, ver sql.NullString
	var started, last sql.NullInt64
	dest := append([]any{&agent, &v.Key.NativeID, &parent, &cwd, &repo, &repoID, &branch, &ver, &started, &last}, extra...)
	if err := row.Scan(dest...); err != nil {
		return v, err
	}
	v.Key.Agent = model.Agent(agent)
	v.ParentID, v.Cwd, v.Repo, v.RepoID, v.Branch, v.AgentVersion = fromStr(parent), fromStr(cwd), fromStr(repo), fromStr(repoID), fromStr(branch), fromStr(ver)
	v.StartedAt, v.LastActiveAt = fromMS(started), fromMS(last)
	return v, nil
}

func (s *database) ListSessions(ctx context.Context, f store.SessionFilter) ([]store.SessionSummary, error) {
	where, args := sessionWhere(f)
	q := "SELECT " + sessionCols + `, t.title,
		(SELECT count(*) FROM turns c WHERE c.agent=s.agent AND c.session=s.native_id)
		FROM sessions s LEFT JOIN titles t ON t.agent=s.agent AND t.session=s.native_id
		WHERE ` + where + " ORDER BY " + sessionOrder
	if f.Limit > 0 || f.Offset > 0 {
		limit := int64(f.Limit)
		if limit <= 0 {
			limit = -1
		}
		q += " LIMIT ? OFFSET ?"
		args = append(args, limit, max(f.Offset, 0))
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []store.SessionSummary
	for rows.Next() {
		var title sql.NullString
		var n int
		v, err := scanSession(rows, &title, &n)
		if err != nil {
			return nil, err
		}
		out = append(out, store.SessionSummary{Session: v, Title: fromStr(title), TurnCount: n})
	}
	return out, rows.Err()
}

func (s *database) GetSession(ctx context.Context, k model.SessionKey) (store.SessionDetail, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return store.SessionDetail{}, err
	}
	defer tx.Rollback()
	var d store.SessionDetail
	var title sql.NullString
	d.Session, err = scanSession(tx.QueryRowContext(ctx, "SELECT "+sessionCols+`, t.title FROM sessions s
		LEFT JOIN titles t ON t.agent=s.agent AND t.session=s.native_id WHERE s.agent=? AND s.native_id=?`, k.Agent, k.NativeID), &title)
	if errors.Is(err, sql.ErrNoRows) {
		return d, fmt.Errorf("sqlite: session %v: %w", k, store.ErrNotFound)
	}
	if err != nil {
		return d, err
	}
	d.Title = fromStr(title)
	key := []any{k.Agent, k.NativeID}
	if err = each(ctx, tx, "SELECT seq, native_id, started_at, ended_at, end_state, model FROM turns WHERE agent=? AND session=? ORDER BY seq", key, func(r *sql.Rows) error {
		v := model.Turn{Session: k}
		var native, mdl sql.NullString
		var started, ended sql.NullInt64
		var end string
		if err := r.Scan(&v.Seq, &native, &started, &ended, &end, &mdl); err != nil {
			return err
		}
		v.NativeID, v.StartedAt, v.EndedAt, v.End, v.Model = fromStr(native), fromMS(started), fromMS(ended), model.TurnEnd(end), fromStr(mdl)
		d.Turns = append(d.Turns, v)
		return nil
	}); err != nil {
		return d, err
	}
	if err = each(ctx, tx, "SELECT turn, seq, kind, text, bytes, at FROM items WHERE agent=? AND session=? ORDER BY turn, seq", key, func(r *sql.Rows) error {
		v := model.Item{Session: k}
		var kind string
		var text sql.NullString
		var at sql.NullInt64
		if err := r.Scan(&v.TurnSeq, &v.Seq, &kind, &text, &v.Bytes, &at); err != nil {
			return err
		}
		v.Kind, v.Text, v.At = model.ItemKind(kind), fromStr(text), fromMS(at)
		d.Items = append(d.Items, v)
		return nil
	}); err != nil {
		return d, err
	}
	if err = each(ctx, tx, "SELECT turn, item_seq, native_id, name, arg_summary, result_item_seq, ok, duration_ns FROM tool_calls WHERE agent=? AND session=? ORDER BY turn, item_seq", key, func(r *sql.Rows) error {
		v := model.ToolCall{Session: k}
		var native, args sql.NullString
		var res, ok, dur sql.NullInt64
		if err := r.Scan(&v.TurnSeq, &v.ItemSeq, &native, &v.Name, &args, &res, &ok, &dur); err != nil {
			return err
		}
		v.NativeID, v.ArgSummary = fromStr(native), fromStr(args)
		if res.Valid {
			n := int(res.Int64)
			v.ResultItemSeq = &n
		}
		if ok.Valid {
			b := ok.Int64 != 0
			v.OK = &b
		}
		if dur.Valid {
			x := time.Duration(dur.Int64)
			v.Duration = &x
		}
		d.ToolCalls = append(d.ToolCalls, v)
		return nil
	}); err != nil {
		return d, err
	}
	if err = each(ctx, tx, "SELECT turn, key, input, output, cache_read, cache_write, cost_usd FROM usage WHERE agent=? AND session=? ORDER BY turn, key", key, func(r *sql.Rows) error {
		v := model.Usage{Session: k}
		var in, out, cr, cw sql.NullInt64
		var cost sql.NullFloat64
		if err := r.Scan(&v.TurnSeq, &v.Key, &in, &out, &cr, &cw, &cost); err != nil {
			return err
		}
		v.InputTokens, v.OutputTokens, v.CacheRead, v.CacheWrite = fromI64(in), fromI64(out), fromI64(cr), fromI64(cw)
		if cost.Valid {
			v.CostUSD = &cost.Float64
		}
		d.Usage = append(d.Usage, v)
		return nil
	}); err != nil {
		return d, err
	}
	return d, tx.Commit()
}

func each(ctx context.Context, tx *sql.Tx, q string, args []any, fn func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err = fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *database) Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error) {
	q := `SELECT s.agent, s.path, d.key, d.message, d.at FROM diagnostics d JOIN sources s ON s.id=d.source_id
		ORDER BY d.at DESC, s.path, d.key`
	var args []any
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Diagnostic
	for rows.Next() {
		var v model.Diagnostic
		var agent string
		var at int64
		if err = rows.Scan(&agent, &v.Source.Path, &v.Key, &v.Message, &at); err != nil {
			return nil, err
		}
		v.Source.Agent = model.Agent(agent)
		v.At = time.UnixMilli(at).UTC()
		out = append(out, v)
	}
	return out, rows.Err()
}

var errBadCursor = errors.New("sqlite: invalid search cursor")

// Search runs entirely in SQL: FTS match over textindex tokens (a phrase per
// CJK group, a prefix term per other group), field and session filters,
// ordering and paging. Text is read only for the rows of the page.
func (s *database) Search(ctx context.Context, q store.SearchQuery) (store.SearchPage, error) {
	offset := 0
	if q.Cursor != "" {
		n, err := strconv.Atoi(q.Cursor)
		if err != nil || n < 0 {
			return store.SearchPage{}, errBadCursor
		}
		offset = n
	}
	groups := textindex.Query(q.Text)
	if len(groups) == 0 {
		return store.SearchPage{}, nil
	}
	var terms []string
	for _, g := range groups {
		term := `"` + strings.ReplaceAll(strings.Join(g.Tokens, " "), `"`, `""`) + `"`
		if g.Prefix {
			term += "*"
		}
		terms = append(terms, term)
	}
	match := strings.Join(terms, " AND ")
	fields := q.Fields
	if len(fields) == 0 {
		fields = store.DefaultSearchFields
	}
	var itemFields []any
	wantTitle := false
	for _, f := range fields {
		if f == store.FieldTitle {
			wantTitle = true
		} else {
			itemFields = append(itemFields, string(f))
		}
	}
	var parts []string
	var args []any
	if len(itemFields) > 0 {
		parts = append(parts, `SELECT 0 AS kind, i.id AS rid, i.agent AS agent, i.session AS session, i.turn AS turn, i.seq AS seq, i.field AS field, f.rank AS rank
			FROM items_fts f JOIN items i ON i.id=f.rowid WHERE items_fts MATCH ? AND i.field IN (`+marks(len(itemFields))+`)`)
		args = append(append(args, match), itemFields...)
	}
	if wantTitle {
		parts = append(parts, `SELECT 1, t.id, t.agent, t.session, -1, -1, 'title', f.rank
			FROM titles_fts f JOIN titles t ON t.id=f.rowid WHERE titles_fts MATCH ?`)
		args = append(args, match)
	}
	if len(parts) == 0 {
		return store.SearchPage{}, nil
	}
	where, wargs := sessionWhere(q.Filter)
	order := sessionOrder + ", h.turn, h.seq"
	if q.Sort == store.SortRelevance {
		order = "h.rank, " + order
	}
	limit := int64(-1)
	if q.Limit > 0 {
		limit = int64(q.Limit) + 1 // one extra row tells whether a next page exists
	}
	query := "WITH h AS (" + strings.Join(parts, " UNION ALL ") + `)
		SELECT h.kind, h.rid, h.agent, h.session, h.turn, h.seq, h.field
		FROM h JOIN sessions s ON s.agent=h.agent AND s.native_id=h.session
		WHERE ` + where + " ORDER BY " + order + " LIMIT ? OFFSET ?"
	args = append(append(args, wargs...), limit, offset)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return store.SearchPage{}, err
	}
	defer tx.Rollback()
	type row struct {
		kind int
		rid  int64
		hit  store.SearchHit
	}
	var page []row
	if err = each(ctx, tx, query, args, func(r *sql.Rows) error {
		var x row
		var agent, field string
		var turn, seq int
		if err := r.Scan(&x.kind, &x.rid, &agent, &x.hit.Session.NativeID, &turn, &seq, &field); err != nil {
			return err
		}
		x.hit.Session.Agent, x.hit.Field = model.Agent(agent), store.SearchField(field)
		if x.kind == 0 {
			x.hit.TurnSeq, x.hit.ItemSeq = &turn, &seq
		}
		page = append(page, x)
		return nil
	}); err != nil {
		return store.SearchPage{}, err
	}
	out := store.SearchPage{}
	if q.Limit > 0 && len(page) > q.Limit {
		page = page[:q.Limit]
		out.Next = strconv.Itoa(offset + q.Limit)
	}
	for _, x := range page {
		var text sql.NullString
		if x.kind == 0 {
			err = tx.QueryRowContext(ctx, "SELECT text FROM items WHERE id=?", x.rid).Scan(&text)
		} else {
			err = tx.QueryRowContext(ctx, "SELECT title FROM titles WHERE id=?", x.rid).Scan(&text)
		}
		if err != nil {
			return store.SearchPage{}, err
		}
		x.hit.Snippet = textindex.Snippet(text.String, groups, snippetWidth)
		out.Hits = append(out.Hits, x.hit)
	}
	return out, tx.Commit()
}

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
		u.input, u.output, u.cost, u.has_tokens, u.has_cost
		FROM turns t JOIN sessions s ON s.agent=t.agent AND s.native_id=t.session
		LEFT JOIN (SELECT agent, session, turn,
			sum(input) AS input, sum(output) AS output, sum(cost_usd) AS cost,
			max(input IS NOT NULL OR output IS NOT NULL) AS has_tokens, max(cost_usd IS NOT NULL) AS has_cost
			FROM usage GROUP BY agent, session, turn) u
		  ON u.agent=t.agent AND u.session=t.session AND u.turn=t.seq
		WHERE ` + where
	rows, err := s.db.QueryContext(ctx, query, args...)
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
		var started, in, out, hasTokens, hasCost sql.NullInt64
		var cost sql.NullFloat64
		if err = rows.Scan(&agent, &session, &repoID, &mdl, &started, &in, &out, &cost, &hasTokens, &hasCost); err != nil {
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
		if hasTokens.Int64 == 0 {
			g.row.UnknownTokens++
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
