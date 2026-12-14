package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/store"
)

func null[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func fromNull[T any](v sql.Null[T]) *T {
	if !v.Valid {
		return nil
	}
	return &v.V
}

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

type scanner interface{ Scan(dest ...any) error }

const (
	sourceCols  = "agent, path, unit, fingerprint, cursor, parser_version, last_error"
	sessionCols = "s.agent, s.native_id, s.parent_id, s.cwd, s.repo, s.repo_id, s.branch, s.agent_version, s.started_at, s.last_active_at"
	turnCols    = "seq, native_id, started_at, ended_at, end_state, model"
	itemCols    = `i.turn, i.seq, i.kind, i.text, i.bytes, i.at, i.call_name, i.call_native_id, i.call_args,
		i.result_call_seq, i.result_ok, i.result_duration_ns, r.seq, r.result_ok, r.result_duration_ns`
	itemFrom  = `items i LEFT JOIN items r ON i.kind='tool_call' AND r.session_id=i.session_id AND r.turn=i.turn AND r.result_call_seq=i.seq`
	usageCols = "turn, key, input, output, cache_read, cache_write"
)

func scanSource(r scanner) (store.SourceState, error) {
	var st store.SourceState
	var agent string
	var fingerprint string
	var cursor []byte
	var lastErr sql.Null[string]
	if err := r.Scan(&agent, &st.Ref.Path, &st.Ref.Unit, &fingerprint, &cursor, &st.ParserVersion, &lastErr); err != nil {
		return st, err
	}
	st.Ref.Agent = model.Agent(agent)
	st.Fingerprint = model.Fingerprint(fingerprint)
	if cursor != nil {
		st.Cursor = model.Cursor(cursor)
	}
	st.LastError = fromNull(lastErr)
	return st, nil
}

func scanSession(r scanner, extra ...any) (model.Session, error) {
	var v model.Session
	var agent string
	var parent, cwd, repo, repoID, branch, ver sql.Null[string]
	var started, last sql.NullInt64
	dest := append([]any{&agent, &v.Key.NativeID, &parent, &cwd, &repo, &repoID, &branch, &ver, &started, &last}, extra...)
	if err := r.Scan(dest...); err != nil {
		return v, err
	}
	v.Key.Agent = model.Agent(agent)
	v.ParentID, v.Cwd, v.Repo, v.RepoID, v.Branch, v.AgentVersion = fromNull(parent), fromNull(cwd), fromNull(repo), fromNull(repoID), fromNull(branch), fromNull(ver)
	v.StartedAt, v.LastActiveAt = fromMS(started), fromMS(last)
	return v, nil
}

func scanTurn(r scanner, k model.SessionKey) (model.Turn, error) {
	v := model.Turn{Session: k}
	var native, mdl sql.Null[string]
	var started, ended sql.NullInt64
	var end string
	if err := r.Scan(&v.Seq, &native, &started, &ended, &end, &mdl); err != nil {
		return v, err
	}
	v.NativeID, v.StartedAt, v.EndedAt, v.End, v.Model = fromNull(native), fromMS(started), fromMS(ended), model.TurnEnd(end), fromNull(mdl)
	return v, nil
}

func scanItem(r scanner, k model.SessionKey) (model.Item, error) {
	v := model.Item{Session: k}
	var kind string
	var text, name, native, args sql.Null[string]
	var at sql.NullInt64
	var callSeq, pairedSeq sql.Null[int]
	var ok, pairedOK sql.Null[bool]
	var dur, pairedDur sql.Null[time.Duration]
	if err := r.Scan(&v.TurnSeq, &v.Seq, &kind, &text, &v.Bytes, &at, &name, &native, &args,
		&callSeq, &ok, &dur, &pairedSeq, &pairedOK, &pairedDur); err != nil {
		return v, err
	}
	v.Kind, v.Text, v.At = model.ItemKind(kind), fromNull(text), fromMS(at)
	if name.Valid {
		v.Call = &model.Call{Name: name.V, NativeID: fromNull(native), Args: fromNull(args),
			ResultSeq: fromNull(pairedSeq), OK: fromNull(pairedOK), Duration: fromNull(pairedDur)}
	}
	if callSeq.Valid {
		v.Result = &model.Result{CallSeq: callSeq.V, OK: fromNull(ok), Duration: fromNull(dur)}
	}
	return v, nil
}

func scanUsage(r scanner, k model.SessionKey) (model.Usage, error) {
	v := model.Usage{Session: k}
	var in, out, cr, cw sql.Null[int64]
	if err := r.Scan(&v.TurnSeq, &v.Key, &in, &out, &cr, &cw); err != nil {
		return v, err
	}
	v.InputTokens, v.OutputTokens, v.CacheRead, v.CacheWrite = fromNull(in), fromNull(out), fromNull(cr), fromNull(cw)
	return v, nil
}

var errStop = errors.New("stop")

type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

func each(ctx context.Context, db querier, q string, args []any, fn func(*sql.Rows) error) error {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err = fn(rows); errors.Is(err, errStop) {
			return nil
		} else if err != nil {
			return err
		}
	}
	return rows.Err()
}

func collect[T any](ctx context.Context, db querier, q string, args []any, scan func(scanner) (T, error)) ([]T, error) {
	var out []T
	err := each(ctx, db, q, args, func(r *sql.Rows) error {
		v, err := scan(r)
		out = append(out, v)
		return err
	})
	return out, err
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }
