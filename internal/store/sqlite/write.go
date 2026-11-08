package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/textindex"
)

// writeTx is a write transaction that prepares each distinct statement once:
// a batch repeats the same few statements for every record.
type writeTx struct {
	ctx   context.Context
	tx    *sql.Tx
	stmts map[string]*sql.Stmt
}

func (s *database) beginWrite(ctx context.Context) (*writeTx, error) {
	if s.w == nil {
		return nil, errReadOnly
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &writeTx{ctx: ctx, tx: tx, stmts: map[string]*sql.Stmt{}}, nil
}

func (w *writeTx) stmt(q string) (*sql.Stmt, error) {
	if st, ok := w.stmts[q]; ok {
		return st, nil
	}
	st, err := w.tx.PrepareContext(w.ctx, q)
	if err == nil {
		w.stmts[q] = st
	}
	return st, err
}

func (w *writeTx) exec(q string, args ...any) error {
	st, err := w.stmt(q)
	if err == nil {
		_, err = st.ExecContext(w.ctx, args...)
	}
	return err
}

func (w *writeTx) queryRow(q string, args []any, dest ...any) error {
	st, err := w.stmt(q)
	if err == nil {
		err = st.QueryRowContext(w.ctx, args...).Scan(dest...)
	}
	return err
}

func (w *writeTx) commit() error { return w.tx.Commit() }

// rollback is deferred; after a commit it is a no-op. Statements prepared on
// the transaction are closed with it.
func (w *writeTx) rollback() { w.tx.Rollback() }

// sourceID returns the id of ref's source row, creating it if needed.
func (w *writeTx) sourceID(ref model.SourceRef) (int64, error) {
	if err := w.exec("INSERT INTO sources(agent,path) VALUES(?,?) ON CONFLICT(agent,path) DO NOTHING", ref.Agent, ref.Path); err != nil {
		return 0, err
	}
	var id int64
	err := w.queryRow("SELECT id FROM sources WHERE agent=? AND path=?", []any{ref.Agent, ref.Path}, &id)
	return id, err
}

func (s *database) Apply(ctx context.Context, st store.SourceState, b model.Batch) error {
	w, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer w.rollback()
	src, err := w.sourceID(st.Ref)
	if err != nil {
		return err
	}
	for _, write := range []func(int64, model.Batch) error{
		w.sessions, w.turns, w.items, w.toolCalls, w.usage, w.titles, w.diagnostics,
	} {
		if err = write(src, b); err != nil {
			return err
		}
	}
	if err = w.exec("UPDATE sources SET size=?, mtime_ns=?, cursor=?, parser_version=?, last_error=NULL WHERE id=?",
		st.Fingerprint.Size, st.Fingerprint.ModTime.UnixNano(), []byte(st.Cursor), st.ParserVersion, src); err != nil {
		return err
	}
	return w.commit()
}

// Each write replaces whole records (store.Writer): an upsert overwrites
// every column, including the owning source.

func (w *writeTx) sessions(src int64, b model.Batch) error {
	for _, v := range b.Sessions {
		if err := w.exec(`INSERT INTO sessions(agent,native_id,source_id,parent_id,cwd,repo,repo_id,branch,agent_version,started_at,last_active_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,native_id) DO UPDATE SET source_id=excluded.source_id, parent_id=excluded.parent_id,
			cwd=excluded.cwd, repo=excluded.repo, repo_id=excluded.repo_id, branch=excluded.branch,
			agent_version=excluded.agent_version, started_at=excluded.started_at, last_active_at=excluded.last_active_at`,
			v.Key.Agent, v.Key.NativeID, src, null(v.ParentID), null(v.Cwd), null(v.Repo), null(v.RepoID), null(v.Branch),
			null(v.AgentVersion), ms(v.StartedAt), ms(v.LastActiveAt)); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) turns(src int64, b model.Batch) error {
	for _, v := range b.Turns {
		if err := w.exec(`INSERT INTO turns(agent,session,seq,source_id,native_id,started_at,ended_at,end_state,model)
			VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,session,seq) DO UPDATE SET source_id=excluded.source_id, native_id=excluded.native_id,
			started_at=excluded.started_at, ended_at=excluded.ended_at, end_state=excluded.end_state, model=excluded.model`,
			v.Session.Agent, v.Session.NativeID, v.Seq, src, null(v.NativeID), ms(v.StartedAt), ms(v.EndedAt), string(v.End), null(v.Model)); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) items(src int64, b model.Batch) error {
	for _, v := range b.Items {
		// UPSERT keeps the row id, which is also the FTS rowid.
		var id int64
		if err := w.queryRow(`INSERT INTO items(agent,session,turn,seq,source_id,kind,text,bytes,at) VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,session,turn,seq) DO UPDATE SET source_id=excluded.source_id, kind=excluded.kind,
			text=excluded.text, bytes=excluded.bytes, at=excluded.at RETURNING id`,
			[]any{v.Session.Agent, v.Session.NativeID, v.TurnSeq, v.Seq, src, string(v.Kind), null(v.Text), v.Bytes, ms(v.At)}, &id); err != nil {
			return err
		}
		text, searchable := store.SearchableText(v)
		if err := w.reindex("items_fts", id, searchable, text); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) toolCalls(src int64, b model.Batch) error {
	for _, v := range b.ToolCalls {
		if err := w.exec(`INSERT INTO tool_calls(agent,session,turn,item_seq,source_id,native_id,name,arg_summary,result_item_seq,ok,duration_ns)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,session,turn,item_seq) DO UPDATE SET source_id=excluded.source_id, native_id=excluded.native_id,
			name=excluded.name, arg_summary=excluded.arg_summary, result_item_seq=excluded.result_item_seq, ok=excluded.ok,
			duration_ns=excluded.duration_ns`,
			v.Session.Agent, v.Session.NativeID, v.TurnSeq, v.ItemSeq, src, null(v.NativeID), v.Name, null(v.ArgSummary),
			null(v.ResultItemSeq), null(v.OK), null(v.Duration)); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) usage(src int64, b model.Batch) error {
	for _, v := range b.Usage {
		if err := w.exec(`INSERT INTO usage(agent,session,key,turn,source_id,input,output,cache_read,cache_write,cost_usd)
			VALUES(?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,session,key) DO UPDATE SET turn=excluded.turn, source_id=excluded.source_id, input=excluded.input,
			output=excluded.output, cache_read=excluded.cache_read, cache_write=excluded.cache_write, cost_usd=excluded.cost_usd`,
			v.Session.Agent, v.Session.NativeID, v.Key, v.TurnSeq, src, null(v.InputTokens), null(v.OutputTokens),
			null(v.CacheRead), null(v.CacheWrite), null(v.CostUSD)); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) titles(src int64, b model.Batch) error {
	for _, v := range b.Titles {
		var id int64
		if err := w.queryRow(`INSERT INTO titles(agent,session,source_id,title,updated_at) VALUES(?,?,?,?,?)
			ON CONFLICT(agent,session) DO UPDATE SET source_id=excluded.source_id, title=excluded.title, updated_at=excluded.updated_at RETURNING id`,
			[]any{v.Session.Agent, v.Session.NativeID, src, v.Title, ms(v.UpdatedAt)}, &id); err != nil {
			return err
		}
		if err := w.reindex("titles_fts", id, true, v.Title); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) diagnostics(src int64, b model.Batch) error {
	for _, v := range b.Diagnostics {
		// First-seen time wins: the diagnostic's identity is (source, key).
		if err := w.exec("INSERT OR IGNORE INTO diagnostics(source_id,key,message,at) VALUES(?,?,?,?)",
			src, v.Key, v.Message, v.At.UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// reindex replaces one row's postings; contentless tables need the explicit delete.
func (w *writeTx) reindex(table string, id int64, searchable bool, text string) error {
	if err := w.exec("DELETE FROM "+table+" WHERE rowid=?", id); err != nil {
		return err
	}
	if !searchable {
		return nil
	}
	tokens := textindex.Index(text)
	if tokens == "" {
		return nil
	}
	return w.exec("INSERT INTO "+table+"(rowid,tokens) VALUES(?,?)", id, tokens)
}

// resetOrder deletes index postings before the rows whose ids they use.
var resetOrder = []string{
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
}

func (s *database) ResetSource(ctx context.Context, ref model.SourceRef) error {
	w, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer w.rollback()
	var src int64
	err = w.queryRow("SELECT id FROM sources WHERE agent=? AND path=?", []any{ref.Agent, ref.Path}, &src)
	if errors.Is(err, sql.ErrNoRows) {
		return w.commit()
	}
	if err != nil {
		return err
	}
	for _, q := range resetOrder {
		if err = w.exec(q, src); err != nil {
			return err
		}
	}
	return w.commit()
}

func (s *database) MarkSourceError(ctx context.Context, ref model.SourceRef, msg string) error {
	w, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer w.rollback()
	src, err := w.sourceID(ref)
	if err != nil {
		return err
	}
	if err = w.exec("UPDATE sources SET last_error=? WHERE id=?", msg, src); err != nil {
		return err
	}
	return w.commit()
}
