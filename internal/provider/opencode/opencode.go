package opencode

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite"

	"asx/internal/model"
	"asx/internal/provider"
)

const Agent model.Agent = "opencode"

var _ provider.Provider = (*Provider)(nil)

type Snapshots interface {
	Acquire(ctx context.Context, sources []string) ([]string, func(), error)
}

type Provider struct {
	dir   string
	db    string
	snaps Snapshots
}

func New(home string, snaps Snapshots) *Provider {
	dir := filepath.Join(home, ".local", "share", "opencode")
	return &Provider{dir: dir, db: filepath.Join(dir, "opencode.db"), snaps: snaps}
}

func (*Provider) Info() provider.Info {
	return provider.Info{Agent: Agent, DisplayName: "OpenCode", ParserVersion: 1, Coverage: coverage}
}

var errNoSnapshots = errors.New("opencode: no snapshot directory")

func (p *Provider) Detect(ctx context.Context) (provider.Detection, error) {
	info, err := os.Stat(p.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return provider.Detection{DataDir: p.dir}, nil
	}
	if err != nil {
		return provider.Detection{}, err
	}
	return provider.Detection{Installed: info.IsDir(), DataDir: p.dir}, nil
}

func (p *Provider) Inventory(ctx context.Context) (provider.Inventory, error) {
	d, err := p.Detect(ctx)
	if err != nil || !d.Installed {
		return provider.Inventory{}, err
	}
	inv := provider.Inventory{Watch: []string{p.dir}}
	if _, err := os.Stat(p.db); errors.Is(err, fs.ErrNotExist) {
		return inv, nil
	} else if err != nil {
		return provider.Inventory{}, err
	}
	err = p.query(ctx, func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, unitQuery+" ORDER BY s.id")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			u, err := p.scanUnit(rows)
			if err != nil {
				return err
			}
			inv.Units = append(inv.Units, u)
		}
		return rows.Err()
	})
	if errors.Is(err, fs.ErrNotExist) {
		return inv, nil
	}
	if err != nil {
		return provider.Inventory{}, err
	}
	return inv, nil
}

func (p *Provider) Route(path string) provider.Route {
	if path == p.db || path == p.db+"-wal" {
		return provider.Route{Rescan: true}
	}
	return provider.Route{}
}

func (p *Provider) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	if err := p.check(ref); err != nil {
		return provider.Unit{}, err
	}
	var u provider.Unit
	err := p.query(ctx, func(db *sql.DB) error {
		var err error
		u, err = p.scanUnit(db.QueryRowContext(ctx, unitQuery+" WHERE s.id = ?", ref.Unit))
		return err
	})
	return u, p.missing(ref, err)
}

func (p *Provider) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if err := p.check(ref); err != nil {
		return provider.SourceProject{}, err
	}
	var s sessionRow
	err := p.query(ctx, func(db *sql.DB) error {
		var err error
		s, err = readSession(ctx, db, ref.Unit)
		return err
	})
	if err = p.missing(ref, err); err != nil {
		return provider.SourceProject{}, err
	}
	project := provider.SourceProject{Session: model.SessionKey{Agent: Agent, NativeID: s.id}, Cwd: s.directory, ParentID: s.parent.String}
	if err := project.Check(Agent); err != nil {
		return provider.SourceProject{}, err
	}
	return project, nil
}

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cursor model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if err := p.check(ref); err != nil {
		return provider.ParseResult{}, err
	}
	var rec record
	err := p.query(ctx, func(db *sql.DB) error {
		var err error
		rec, err = readRecord(ctx, db, ref.Unit)
		return err
	})
	if err = p.missing(ref, err); err != nil {
		return provider.ParseResult{}, err
	}
	return provider.ParseResult{Batch: build(ref, rec)}, nil
}

func (p *Provider) check(ref model.SourceRef) error {
	if ref.Agent != Agent || ref.Path != p.db || ref.Unit == "" {
		return fmt.Errorf("opencode: not a session of %s: %+v: %w", p.db, ref, provider.ErrBroken)
	}
	return nil
}

func (p *Provider) missing(ref model.SourceRef, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("opencode: session %s: %w", ref.Unit, fs.ErrNotExist)
	}
	return err
}

func (p *Provider) query(ctx context.Context, fn func(*sql.DB) error) error {
	if p.snaps == nil {
		return errNoSnapshots
	}
	files, release, err := p.snaps.Acquire(ctx, []string{p.db, p.db + "-wal"})
	if err != nil {
		return err
	}
	defer release()
	u := url.URL{Scheme: "file", Path: files[0]}
	q := u.Query()
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	err = fn(db)
	return errors.Join(err, db.Close())
}

const unitQuery = `SELECT s.id, s.time_updated,
	(SELECT count(*) || ':' || coalesce(max(m.time_updated), 0) || ':' || coalesce(sum(m.time_updated - m.time_created), 0) FROM session_message m WHERE m.session_id = s.id),
	(SELECT count(*) || ':' || coalesce(max(p.time_updated), 0) || ':' || coalesce(sum(p.time_updated - p.time_created), 0) FROM session_part p WHERE p.session_id = s.id),
	max(s.time_updated,
		coalesce((SELECT max(m.time_updated) FROM session_message m WHERE m.session_id = s.id), 0),
		coalesce((SELECT max(p.time_updated) FROM session_part p WHERE p.session_id = s.id), 0))
	FROM session_v2 s`

type scanner interface{ Scan(dest ...any) error }

func (p *Provider) scanUnit(row scanner) (provider.Unit, error) {
	var id, messages, parts string
	var updated, latest int64
	if err := row.Scan(&id, &updated, &messages, &parts, &latest); err != nil {
		return provider.Unit{}, err
	}
	return provider.Unit{
		Ref:         model.SourceRef{Agent: Agent, Path: p.db, Unit: id},
		Mode:        provider.Replace,
		Fingerprint: model.Fingerprint(strconv.FormatInt(updated, 10) + "/" + messages + "/" + parts),
		Modified:    time.UnixMilli(latest).UTC(),
	}, nil
}
