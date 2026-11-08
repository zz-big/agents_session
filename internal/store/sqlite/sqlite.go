// Package sqlite implements store on SQLite (WAL, contentless FTS5).
//
// A read-write store holds two pools: one connection for writes, and several
// read-only connections, so WAL readers never wait for the capture writer and
// a slow query never delays a commit.
//
// Every model record has its own table with real columns, so filtering,
// ordering and paging run in SQL. Rows record the integer id of the source
// that produced them; ResetSource deletes by that id. Search indexes are
// contentless FTS5 tables over textindex tokens: the original text is stored
// once, in the record table, and the index keeps only postings.
//
// Files: schema.go (tables, rebuild), write.go (Apply, reset), scan.go (row
// conversion), sessions.go, items.go, search.go, stats.go (reads).
package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"asx/internal/store"
	_ "modernc.org/sqlite"
)

type Mode int

const (
	ReadWrite Mode = iota
	ReadOnly
)

// readConns bounds concurrent reads; the app issues a handful at most.
const readConns = 4

// database writes through w (nil when read-only) and reads through r.
type database struct {
	w, r *sql.DB
}

var errReadOnly = errors.New("sqlite: store is read-only")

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
	s := &database{}
	if mode == ReadWrite {
		// WAL with synchronous=NORMAL is durable against application crashes;
		// a power loss can drop the last commits, which capture redoes from
		// the agent files.
		if s.w, err = open(abs, "rwc", 1, "journal_mode(WAL)", "synchronous(NORMAL)"); err == nil {
			err = s.initialize()
		}
	}
	if err == nil {
		s.r, err = open(abs, "ro", readConns, "query_only(1)")
	}
	if err == nil && mode == ReadOnly {
		var version int
		err = s.r.QueryRow("PRAGMA user_version").Scan(&version)
		if err == nil && version != schemaVersion {
			err = fmt.Errorf("schema version %d (expected %d); start the app to rebuild the database", version, schemaVersion)
		}
	}
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	return s, nil
}

func open(path, mode string, conns int, pragmas ...string) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	q.Set("mode", mode)
	for _, p := range append(pragmas, "busy_timeout(5000)") {
		q.Add("_pragma", p)
	}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(conns)
	db.SetMaxIdleConns(conns)
	if err = db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (s *database) Close() error {
	var errs []error
	for _, db := range []*sql.DB{s.r, s.w} {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	return errors.Join(errs...)
}
