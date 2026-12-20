package dbsource

import (
	"context"
	"database/sql"
	"errors"

	"asx/internal/pathutil"
	_ "modernc.org/sqlite"
)

type Snapshots interface {
	Acquire(ctx context.Context, sources []string) ([]string, func(), error)
}

type Database struct {
	Path  string
	Snaps Snapshots
}

var errNoSnapshots = errors.New("dbsource: no snapshot directory")

func (d Database) Files() []string { return []string{d.Path, d.Path + "-wal"} }

func (d Database) Query(ctx context.Context, fn func(*sql.DB) error) error {
	if d.Snaps == nil {
		return errNoSnapshots
	}
	files, release, err := d.Snaps.Acquire(ctx, d.Files())
	if err != nil {
		return err
	}
	defer release()
	u := pathutil.FileURI(files[0])
	q := u.Query()
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	return errors.Join(fn(db), db.Close())
}
