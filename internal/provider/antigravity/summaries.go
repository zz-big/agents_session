package antigravity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"asx/internal/model"
	"asx/internal/pathutil"
	"asx/internal/provider"
	"asx/internal/provider/dbsource"
	"asx/internal/provider/linefile"
)

type summary struct{ id, title, workspaces, parent string }

const summariesQuery = `SELECT conversation_id, title, workspace_uris, parent_conversation_id
	FROM conversation_summaries WHERE app_data_dir IN ('', ?) ORDER BY conversation_id`

type listing struct {
	stamp string
	rows  map[string]summary
}

func (p *Provider) database(root string) dbsource.Database {
	return dbsource.Database{Path: filepath.Join(root, summariesName), Snaps: p.snaps}
}

func stampOf(files []string) (string, error) {
	stamp := ""
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err == nil {
			stamp += strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
		}
		stamp += "/"
	}
	return stamp, nil
}

func (p *Provider) summaries(ctx context.Context, root string) (map[string]summary, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	db := p.database(root)
	stamp, err := stampOf(db.Files())
	if err != nil {
		return nil, err
	}
	if last, ok := p.listed[root]; ok && last.stamp == stamp {
		return last.rows, nil
	}
	rows, err := readSummaries(ctx, db, filepath.Base(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.listed[root] = listing{stamp, rows}
	return rows, nil
}

func readSummaries(ctx context.Context, db dbsource.Database, app string) (map[string]summary, error) {
	out := map[string]summary{}
	err := db.Query(ctx, func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, summariesQuery, app)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s summary
			if err := rows.Scan(&s.id, &s.title, &s.workspaces, &s.parent); err != nil {
				return err
			}
			out[s.id] = s
		}
		return rows.Err()
	})
	return out, err
}

func (s summary) cwd() (string, error) {
	if s.workspaces == "" {
		return "", nil
	}
	var uris []string
	if err := json.Unmarshal([]byte(s.workspaces), &uris); err != nil {
		return "", errors.New("workspace_uris is not a list of URIs")
	}
	for _, uri := range uris {
		if u, err := url.Parse(uri); err == nil {
			if cwd := pathutil.FromFileURI(u); cwd != "" {
				return cwd, nil
			}
		}
	}
	return "", nil
}

func (s summary) digest() string {
	sum := sha256.Sum256([]byte(s.workspaces + "\x00" + s.parent + "\x00" + s.title))
	return hex.EncodeToString(sum[:8])
}

func (p *Provider) Inventory(ctx context.Context) (provider.Inventory, error) {
	d, err := p.Detect(ctx)
	if err != nil || !d.Installed {
		return provider.Inventory{}, err
	}
	inv, err := p.Layout.Inventory(ctx)
	if err != nil {
		return provider.Inventory{}, err
	}
	inv.Watch = nil
	for _, root := range p.Roots {
		if _, err := os.Stat(root); err == nil {
			inv.Watch = append(inv.Watch, root)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return provider.Inventory{}, err
		}
	}
	for i, u := range inv.Units {
		known, err := p.withSummary(ctx, u)
		if ctx.Err() != nil {
			return provider.Inventory{}, ctx.Err()
		}
		if err == nil {
			inv.Units[i] = known
		}
	}
	return inv, nil
}

func (p *Provider) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	u, err := p.Layout.Stat(ctx, ref)
	if err != nil {
		return provider.Unit{}, err
	}
	return p.withSummary(ctx, u)
}

func (p *Provider) withSummary(ctx context.Context, u provider.Unit) (provider.Unit, error) {
	_, s, err := p.summaryOf(ctx, u.Ref)
	if err != nil {
		return provider.Unit{}, err
	}
	u.Fingerprint += model.Fingerprint("/" + s.digest())
	return u, nil
}

func (p *Provider) summaryOf(ctx context.Context, ref model.SourceRef) (string, summary, error) {
	root, id, ok := p.session(ref)
	if !ok {
		return "", summary{}, fmt.Errorf("antigravity: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	known, err := p.summaries(ctx, root)
	return id, known[id], err
}

type sessions struct{ p *Provider }

func (s sessions) open(ctx context.Context, ref model.SourceRef) (linefile.Source, error) {
	id, row, err := s.p.summaryOf(ctx, ref)
	if err != nil {
		return nil, err
	}
	cwd, err := row.cwd()
	if err != nil {
		return nil, fmt.Errorf("antigravity: summary of %s: %w: %w", id, provider.ErrProjectUnknown, err)
	}
	return source(transcripts{p: s.p, id: id, cwd: cwd, summary: row}), nil
}

func (s sessions) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	src, err := s.open(ctx, ref)
	if err != nil {
		return provider.ParseResult{}, err
	}
	return src.Parse(ctx, ref, cur, lim)
}

func (s sessions) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	src, err := s.open(ctx, ref)
	if err != nil {
		return provider.SourceProject{}, err
	}
	return src.Identify(ctx, ref)
}

func (sessions) Catalog() (linefile.Catalog, linefile.Decoder, bool) {
	return source(transcripts{}).Catalog()
}

func source(t transcripts) linefile.Source {
	return linefile.NewSource(t, linefile.Options{Catalog: Catalog})
}
