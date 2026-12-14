package sqlite

import (
	"database/sql"
	"fmt"
	"strings"
)

const schemaVersion = 5

const schema = `
CREATE TABLE sources(
  id INTEGER PRIMARY KEY, agent TEXT NOT NULL, path TEXT NOT NULL, unit TEXT NOT NULL DEFAULT '',
  fingerprint TEXT NOT NULL DEFAULT '',
  cursor BLOB, parser_version INTEGER NOT NULL DEFAULT 0, last_error TEXT,
  UNIQUE(agent, path, unit));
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
  seq INTEGER NOT NULL, source_id INTEGER NOT NULL, kind TEXT NOT NULL,
  text TEXT, bytes INTEGER NOT NULL, at INTEGER,
  UNIQUE(agent, session, turn, seq));
CREATE INDEX items_source ON items(source_id);
CREATE TABLE tool_calls(
  agent TEXT NOT NULL, session TEXT NOT NULL, turn INTEGER NOT NULL, item_seq INTEGER NOT NULL,
  source_id INTEGER NOT NULL, native_id TEXT, name TEXT NOT NULL, arg_summary TEXT,
  result_item_seq INTEGER, ok INTEGER, duration_ns INTEGER,
  PRIMARY KEY(agent, session, turn, item_seq));
CREATE INDEX tool_calls_source ON tool_calls(source_id);
CREATE TABLE attachments(
  agent TEXT NOT NULL, session TEXT NOT NULL, turn INTEGER NOT NULL, item_seq INTEGER NOT NULL, idx INTEGER NOT NULL,
  source_id INTEGER NOT NULL, kind TEXT NOT NULL, name TEXT, media_type TEXT NOT NULL, bytes INTEGER NOT NULL, data BLOB, path TEXT,
  PRIMARY KEY(agent, session, turn, item_seq, idx));
CREATE INDEX attachments_source ON attachments(source_id);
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
