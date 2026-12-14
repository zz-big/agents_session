package sqlite

import (
	"database/sql"
	"fmt"
	"strings"
)

const schemaVersion = 1

const schema = `
CREATE TABLE sources(
  id INTEGER PRIMARY KEY, agent TEXT NOT NULL, path TEXT NOT NULL, unit TEXT NOT NULL DEFAULT '',
  fingerprint TEXT NOT NULL DEFAULT '',
  cursor BLOB, parser_version INTEGER NOT NULL DEFAULT 0, last_error TEXT,
  UNIQUE(agent, path, unit));
CREATE TABLE sessions(
  id INTEGER PRIMARY KEY, agent TEXT NOT NULL, native_id TEXT NOT NULL, source_id INTEGER NOT NULL,
  parent_id TEXT, cwd TEXT, repo TEXT, repo_id TEXT, branch TEXT, agent_version TEXT,
  started_at INTEGER, last_active_at INTEGER,
  UNIQUE(agent, native_id),
  CHECK (agent <> '' AND native_id <> ''));
CREATE INDEX sessions_recent ON sessions(last_active_at DESC);
CREATE INDEX sessions_source ON sessions(source_id);
CREATE TABLE turns(
  session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE, seq INTEGER NOT NULL CHECK (seq >= 0),
  native_id TEXT, started_at INTEGER, ended_at INTEGER,
  end_state TEXT NOT NULL CHECK (end_state IN ('open','completed','interrupted','error','unknown')), model TEXT,
  PRIMARY KEY(session_id, seq)) WITHOUT ROWID;
CREATE TABLE items(
  id INTEGER PRIMARY KEY, session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  turn INTEGER NOT NULL CHECK (turn >= 0), seq INTEGER NOT NULL CHECK (seq >= 0),
  kind TEXT NOT NULL CHECK (kind IN ('user_message','assistant_message','reasoning','tool_call','tool_result','compaction')),
  text TEXT, bytes INTEGER NOT NULL CHECK (bytes >= 0), at INTEGER,
  call_name TEXT, call_native_id TEXT, call_args TEXT,
  result_call_seq INTEGER, result_ok INTEGER, result_duration_ns INTEGER,
  UNIQUE(session_id, turn, seq),
  CHECK (kind <> 'user_message' OR text IS NOT NULL),
  CHECK ((kind = 'tool_call') = (call_name IS NOT NULL AND call_name <> '')),
  CHECK (kind = 'tool_call' OR (call_native_id IS NULL AND call_args IS NULL)),
  CHECK (kind = 'tool_result' OR result_call_seq IS NULL),
  CHECK (result_call_seq IS NOT NULL OR (result_ok IS NULL AND result_duration_ns IS NULL)));
CREATE UNIQUE INDEX items_result ON items(session_id, turn, result_call_seq) WHERE result_call_seq IS NOT NULL;
CREATE TABLE attachments(
  id INTEGER PRIMARY KEY, session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  turn INTEGER NOT NULL, item_seq INTEGER NOT NULL, idx INTEGER NOT NULL CHECK (idx >= 0),
  kind TEXT NOT NULL CHECK (kind IN ('image','document','file')), name TEXT,
  media_type TEXT NOT NULL CHECK (media_type <> ''), bytes INTEGER NOT NULL CHECK (bytes >= 0), data BLOB, path TEXT,
  UNIQUE(session_id, turn, item_seq, idx));
CREATE TABLE usage(
  session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE, key TEXT NOT NULL CHECK (key <> ''),
  turn INTEGER NOT NULL CHECK (turn >= 0), input INTEGER, output INTEGER, cache_read INTEGER, cache_write INTEGER,
  PRIMARY KEY(session_id, key)) WITHOUT ROWID;
CREATE INDEX usage_turn ON usage(session_id, turn);
CREATE TABLE titles(
  id INTEGER PRIMARY KEY, agent TEXT NOT NULL, session TEXT NOT NULL, source_id INTEGER NOT NULL,
  title TEXT NOT NULL,
  UNIQUE(agent, session));
CREATE INDEX titles_source ON titles(source_id);
CREATE TABLE diagnostics(
  source_id INTEGER NOT NULL, key TEXT NOT NULL, code TEXT NOT NULL, message TEXT NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(source_id, key));
CREATE VIRTUAL TABLE items_fts USING fts5(tokens, content='', contentless_delete=1, tokenize='unicode61 remove_diacritics 0');
CREATE VIRTUAL TABLE titles_fts USING fts5(tokens, content='', contentless_delete=1, tokenize='unicode61 remove_diacritics 0');
`

func (s *database) initialize() error {
	tx, err := s.w.Begin()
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
