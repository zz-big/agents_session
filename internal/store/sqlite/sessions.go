package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/store"
)

func (s *database) SourceState(ctx context.Context, ref model.SourceRef) (store.SourceState, bool, error) {
	st, err := scanSource(s.r.QueryRowContext(ctx, "SELECT "+sourceCols+" FROM sources WHERE agent=? AND path=?", ref.Agent, ref.Path))
	if errors.Is(err, sql.ErrNoRows) {
		return store.SourceState{}, false, nil
	}
	return st, err == nil, err
}

func (s *database) ListSources(ctx context.Context) ([]store.SourceState, error) {
	return collect(ctx, s.r, "SELECT "+sourceCols+" FROM sources ORDER BY path, agent", nil, scanSource)
}

func (s *database) Counts(ctx context.Context) (store.Counts, error) {
	var c store.Counts
	err := s.r.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM sources), (SELECT count(*) FROM sources WHERE last_error IS NOT NULL),
		(SELECT count(*) FROM sessions), (SELECT count(*) FROM diagnostics)`).Scan(&c.Sources, &c.SourcesWithErrors, &c.Sessions, &c.Diagnostics)
	return c, err
}

func (s *database) SourceErrors(ctx context.Context, limit int) ([]store.SourceError, error) {
	q, args := "SELECT agent, path, last_error FROM sources WHERE last_error IS NOT NULL ORDER BY path, agent", []any(nil)
	if limit > 0 {
		q, args = q+" LIMIT ?", []any{limit}
	}
	return collect(ctx, s.r, q, args, func(r scanner) (store.SourceError, error) {
		var v store.SourceError
		var agent string
		err := r.Scan(&agent, &v.Ref.Path, &v.Error)
		v.Ref.Agent = model.Agent(agent)
		return v, err
	})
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
	if f.CwdUnder != nil {
		path := filepath.Clean(*f.CwdUnder)
		if path == "/" {
			conds = append(conds, "s.cwd IS NOT NULL")
		} else {
			// LIKE is ASCII-case-insensitive by default. The exact prefix
			// comparison enforces the same byte semantics as memstore.
			prefix := path + "/"
			escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(prefix)
			conds = append(conds, "(s.cwd = ? OR (s.cwd LIKE ? ESCAPE '\\' AND substr(s.cwd,1,length(?)) = ?))")
			args = append(args, path, escaped+"%", prefix, prefix)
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

// sessionKeys is the order of store.SessionQuery written as keys that all
// ascend, so a cursor position compares as one row value: unknown activity
// last, newest first, then agent and native id. Unknown times share 0 and
// are ordered by the key alone. sessionKeyCols selects the two computed keys.
const (
	sessionKeys    = "(s.last_active_at IS NULL), -coalesce(s.last_active_at, 0), s.agent, s.native_id"
	sessionKeyCols = "(s.last_active_at IS NULL), -coalesce(s.last_active_at, 0)"
)

// sessionPos is a position in session order, the values of sessionKeys.
type sessionPos struct {
	Unknown int64  `json:"u"`
	At      int64  `json:"t"`
	Agent   string `json:"a"`
	ID      string `json:"i"`
}

func (p sessionPos) args() []any { return []any{p.Unknown, p.At, p.Agent, p.ID} }

func (s *database) ListSessions(ctx context.Context, q store.SessionQuery) (store.SessionPage, error) {
	where, args := sessionWhere(q.Filter)
	if q.Cursor != "" {
		var p sessionPos
		if err := store.DecodeCursor(q, q.Cursor, &p); err != nil {
			return store.SessionPage{}, err
		}
		where += " AND (" + sessionKeys + ") > (?,?,?,?)"
		args = append(args, p.args()...)
	}
	limit := store.PageSize(q.Limit)
	query := "SELECT " + sessionCols + `, t.title,
		(SELECT count(*) FROM turns c WHERE c.agent=s.agent AND c.session=s.native_id), ` + sessionKeyCols + `
		FROM sessions s LEFT JOIN titles t ON t.agent=s.agent AND t.session=s.native_id
		WHERE ` + where + " ORDER BY " + sessionKeys + " LIMIT ?"
	var out store.SessionPage
	var last sessionPos
	err := each(ctx, s.r, query, append(args, limit+1), func(r *sql.Rows) error {
		if len(out.Sessions) == limit {
			out.Next = store.EncodeCursor(q, last)
			return errStop
		}
		var title sql.Null[string]
		var n int
		v, err := scanSession(r, &title, &n, &last.Unknown, &last.At)
		if err != nil {
			return err
		}
		last.Agent, last.ID = string(v.Key.Agent), v.Key.NativeID
		out.Sessions = append(out.Sessions, store.SessionSummary{Session: v, Title: fromNull(title), TurnCount: n})
		return nil
	})
	return out, err
}

func (s *database) GetSession(ctx context.Context, k model.SessionKey) (store.SessionDetail, error) {
	tx, err := s.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return store.SessionDetail{}, err
	}
	defer tx.Rollback()
	var d store.SessionDetail
	var title sql.Null[string]
	d.Session, err = scanSession(tx.QueryRowContext(ctx, "SELECT "+sessionCols+`, t.title FROM sessions s
		LEFT JOIN titles t ON t.agent=s.agent AND t.session=s.native_id WHERE s.agent=? AND s.native_id=?`, k.Agent, k.NativeID), &title)
	if errors.Is(err, sql.ErrNoRows) {
		return d, fmt.Errorf("sqlite: session %v: %w", k, store.ErrNotFound)
	}
	if err != nil {
		return d, err
	}
	d.Title = fromNull(title)
	key := []any{k.Agent, k.NativeID}
	if d.Turns, err = collect(ctx, tx, "SELECT "+turnCols+" FROM turns WHERE agent=? AND session=? ORDER BY seq", key,
		func(r scanner) (model.Turn, error) { return scanTurn(r, k) }); err != nil {
		return d, err
	}
	if d.Usage, err = collect(ctx, tx, "SELECT "+usageCols+" FROM usage WHERE agent=? AND session=? ORDER BY turn, key", key,
		func(r scanner) (model.Usage, error) { return scanUsage(r, k) }); err != nil {
		return d, err
	}
	return d, tx.Commit()
}

// Diagnostics is bounded by the number of distinct problems in agent files,
// which stays small, so it is not paged; limit <= 0 returns all.
func (s *database) Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error) {
	q := `SELECT s.agent, s.path, d.key, d.message, d.at FROM diagnostics d JOIN sources s ON s.id=d.source_id
		ORDER BY d.at DESC, s.path, d.key`
	var args []any
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	return collect(ctx, s.r, q, args, func(r scanner) (model.Diagnostic, error) {
		var v model.Diagnostic
		var agent string
		var at int64
		err := r.Scan(&agent, &v.Source.Path, &v.Key, &v.Message, &at)
		v.Source.Agent = model.Agent(agent)
		v.At = time.UnixMilli(at).UTC()
		return v, err
	})
}
