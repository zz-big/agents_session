package opencode

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"asx/internal/model"
	"asx/internal/provider"
	_ "modernc.org/sqlite"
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
	return provider.Info{Agent: Agent, DisplayName: "OpenCode", ParserVersion: 1, Coverage: coverage, SkillDir: filepath.Join(".config", "opencode", "skills")}
}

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
