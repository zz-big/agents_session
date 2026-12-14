package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/textindex"
)

type writeTx struct {
	ctx   context.Context
	tx    *sql.Tx
	stmts map[string]*sql.Stmt
	ids   map[model.SessionKey]int64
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
	return &writeTx{ctx: ctx, tx: tx, stmts: map[string]*sql.Stmt{}, ids: map[model.SessionKey]int64{}}, nil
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

func (w *writeTx) rollback() { w.tx.Rollback() }

func (w *writeTx) sourceID(ref model.SourceRef) (int64, error) {
	var id int64
	err := w.queryRow("INSERT INTO sources(agent,path,unit) VALUES(?,?,?) ON CONFLICT(agent,path,unit) DO UPDATE SET agent=excluded.agent RETURNING id",
		[]any{ref.Agent, ref.Path, ref.Unit}, &id)
	return id, err
}

func (s *database) Apply(ctx context.Context, st store.SourceState, b model.Batch) error {
	w, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer w.rollback()
	if err = w.apply(st, b); err != nil {
		return err
	}
	return w.commit()
}

func (s *database) Replace(ctx context.Context, st store.SourceState, b model.Batch) error {
	w, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer w.rollback()
	if err = w.reset(st.Ref); err != nil {
		return err
	}
	if err = w.apply(st, b); err != nil {
		return err
	}
	return w.commit()
}

func (w *writeTx) apply(st store.SourceState, b model.Batch) error {
	src, err := w.sourceID(st.Ref)
	if err != nil {
		return err
	}
	for _, write := range []func(int64, model.Batch) error{
		w.sessions, w.turns, w.items, w.attachments, w.usage, w.titles, w.diagnostics,
	} {
		if err = write(src, b); err != nil {
			return err
		}
	}
	return w.exec("UPDATE sources SET fingerprint=?, cursor=?, parser_version=?, last_error=NULL WHERE id=?",
		string(st.Fingerprint), []byte(st.Cursor), st.ParserVersion, src)
}

func (w *writeTx) sessionID(k model.SessionKey) (int64, error) {
	if id, ok := w.ids[k]; ok {
		return id, nil
	}
	var id int64
	err := w.queryRow("SELECT id FROM sessions WHERE agent=? AND native_id=?", []any{k.Agent, k.NativeID}, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("sqlite: rows for session %s/%s, which is not stored", k.Agent, k.NativeID)
	}
	if err == nil {
		w.ids[k] = id
	}
	return id, err
}

func (w *writeTx) sessions(src int64, b model.Batch) error {
	for _, v := range b.Sessions {
		var id int64
		if err := w.queryRow(`INSERT INTO sessions(agent,native_id,source_id,parent_id,cwd,repo,repo_id,branch,agent_version,started_at,last_active_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(agent,native_id) DO UPDATE SET source_id=excluded.source_id, parent_id=excluded.parent_id,
			cwd=excluded.cwd, repo=excluded.repo, repo_id=excluded.repo_id, branch=excluded.branch,
			agent_version=excluded.agent_version, started_at=excluded.started_at, last_active_at=excluded.last_active_at RETURNING id`,
			[]any{v.Key.Agent, v.Key.NativeID, src, null(v.ParentID), null(v.Cwd), null(v.Repo), null(v.RepoID), null(v.Branch),
				null(v.AgentVersion), ms(v.StartedAt), ms(v.LastActiveAt)}, &id); err != nil {
			return err
		}
		w.ids[v.Key] = id
	}
	return nil
}

func (w *writeTx) turns(_ int64, b model.Batch) error {
	for _, v := range b.Turns {
		sid, err := w.sessionID(v.Session)
		if err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO turns(session_id,seq,native_id,started_at,ended_at,end_state,model) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(session_id,seq) DO UPDATE SET native_id=excluded.native_id,
			started_at=excluded.started_at, ended_at=excluded.ended_at, end_state=excluded.end_state, model=excluded.model`,
			sid, v.Seq, null(v.NativeID), ms(v.StartedAt), ms(v.EndedAt), string(v.End), null(v.Model)); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) items(_ int64, b model.Batch) error {
	for _, v := range b.Items {
		sid, err := w.sessionID(v.Session)
		if err != nil {
			return err
		}
		var call model.Call
		if v.Call != nil {
			call = *v.Call
		}
		var result model.Result
		var resultSeq *int
		if v.Result != nil {
			result, resultSeq = *v.Result, &v.Result.CallSeq
		}
		var name *string
		if v.Call != nil {
			name = &call.Name
		}
		var id int64
		if err := w.queryRow(`INSERT INTO items(session_id,turn,seq,kind,text,bytes,at,call_name,call_native_id,call_args,result_call_seq,result_ok,result_duration_ns)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(session_id,turn,seq) DO UPDATE SET kind=excluded.kind, text=excluded.text, bytes=excluded.bytes, at=excluded.at,
			call_name=excluded.call_name, call_native_id=excluded.call_native_id, call_args=excluded.call_args,
			result_call_seq=excluded.result_call_seq, result_ok=excluded.result_ok, result_duration_ns=excluded.result_duration_ns RETURNING id`,
			[]any{sid, v.TurnSeq, v.Seq, string(v.Kind), null(v.Text), v.Bytes, ms(v.At), null(name), null(call.NativeID), null(call.Args),
				null(resultSeq), null(result.OK), null(result.Duration)}, &id); err != nil {
			return err
		}
		text, searchable := store.SearchableText(v)
		if err := w.reindex("items_fts", id, searchable, text); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) attachments(_ int64, b model.Batch) error {
	for _, v := range b.Attachments {
		sid, err := w.sessionID(v.Session)
		if err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO attachments(session_id,turn,item_seq,idx,kind,name,media_type,bytes,data,path)
			VALUES(?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(session_id,turn,item_seq,idx) DO UPDATE SET kind=excluded.kind,
			name=excluded.name, media_type=excluded.media_type, bytes=excluded.bytes, data=excluded.data, path=excluded.path`,
			sid, v.TurnSeq, v.ItemSeq, v.Index, string(v.Kind), null(v.Name), v.MediaType, v.Bytes, v.Data, null(v.Path)); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) usage(_ int64, b model.Batch) error {
	for _, v := range b.Usage {
		sid, err := w.sessionID(v.Session)
		if err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO usage(session_id,key,turn,input,output,cache_read,cache_write) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(session_id,key) DO UPDATE SET turn=excluded.turn, input=excluded.input,
			output=excluded.output, cache_read=excluded.cache_read, cache_write=excluded.cache_write`,
			sid, v.Key, v.TurnSeq, null(v.InputTokens), null(v.OutputTokens), null(v.CacheRead), null(v.CacheWrite)); err != nil {
			return err
		}
	}
	return nil
}

func (w *writeTx) titles(src int64, b model.Batch) error {
	for _, v := range b.Titles {
		var id int64
		if err := w.queryRow(`INSERT INTO titles(agent,session,source_id,title) VALUES(?,?,?,?)
			ON CONFLICT(agent,session) DO UPDATE SET source_id=excluded.source_id, title=excluded.title RETURNING id`,
			[]any{v.Session.Agent, v.Session.NativeID, src, v.Title}, &id); err != nil {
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
		if err := w.exec("INSERT OR IGNORE INTO diagnostics(source_id,key,code,message,at) VALUES(?,?,?,?,?)",
			src, v.Key, string(v.Code), v.Message, v.At.UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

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

var resetOrder = []string{
	"DELETE FROM items_fts WHERE rowid IN (SELECT i.id FROM items i JOIN sessions s ON s.id=i.session_id WHERE s.source_id=?)",
	"DELETE FROM titles_fts WHERE rowid IN (SELECT id FROM titles WHERE source_id=?)",
	"DELETE FROM titles WHERE source_id=?",
	"DELETE FROM sessions WHERE source_id=?",
	"DELETE FROM diagnostics WHERE source_id=?",
	"DELETE FROM sources WHERE id=?",
}

func (s *database) ResetSource(ctx context.Context, ref model.SourceRef) error {
	w, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer w.rollback()
	if err = w.reset(ref); err != nil {
		return err
	}
	return w.commit()
}

func (w *writeTx) reset(ref model.SourceRef) error {
	var src int64
	err := w.queryRow("SELECT id FROM sources WHERE agent=? AND path=? AND unit=?", []any{ref.Agent, ref.Path, ref.Unit}, &src)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, q := range resetOrder {
		if err = w.exec(q, src); err != nil {
			return err
		}
	}
	return nil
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
