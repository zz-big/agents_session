package sqlite

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"

	"asx/internal/pathutil"
	"asx/internal/store"
	"modernc.org/sqlite"
)

type Mode int

const (
	ReadWrite Mode = iota
	ReadOnly
)

const readConns = 4

type database struct {
	w, r *sql.DB
}

var errReadOnly = errors.New("sqlite: store is read-only")

const writerDriver = "asx-sqlite-writer"

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("asx_path_under", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		base, baseOK := args[0].(string)
		cwd, cwdOK := args[1].(string)
		return baseOK && cwdOK && pathutil.Under(base, cwd), nil
	})
	d := &sqlite.Driver{}
	d.RegisterConnectionHook(func(c sqlite.ExecQuerierContext, _ string) error {
		fc, ok := c.(sqlite.FileControl)
		if !ok {
			return errors.New("sqlite: driver connection lacks file control")
		}
		_, err := fc.FileControlPersistWAL("main", 1)
		return err
	})
	sql.Register(writerDriver, d)
}

var _ store.Store = (*database)(nil)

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
		if s.w, err = open(writerDriver, abs, "rwc", 1, "journal_mode(WAL)", "synchronous(NORMAL)", "foreign_keys(1)"); err == nil {
			err = s.initialize()
		}
	}
	if err == nil {
		s.r, err = open("sqlite", abs, "ro", readConns, "query_only(1)")
	}
	if err == nil && mode == ReadOnly {
		var version int
		err = s.r.QueryRow("PRAGMA user_version").Scan(&version)
		if err == nil && version != schemaVersion {
			err = fmt.Errorf("schema version %d (expected %d); capture again or start the desktop app to rebuild it", version, schemaVersion)
		}
	}
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	return s, nil
}

func open(driver, path, mode string, conns int, pragmas ...string) (*sql.DB, error) {
	u := pathutil.FileURI(path)
	q := u.Query()
	q.Set("mode", mode)
	for _, p := range append(pragmas, "busy_timeout(5000)") {
		q.Add("_pragma", p)
	}
	u.RawQuery = q.Encode()
	db, err := sql.Open(driver, u.String())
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
