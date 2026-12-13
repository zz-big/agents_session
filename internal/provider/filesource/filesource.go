package filesource

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
)

type Layout struct {
	Agent   model.Agent
	DataDir string
	Watch   string
	Roots   []string
	Files   []string
	Descend func(root, rel string) bool
	Match   func(root, rel string) bool
	Version func(ctx context.Context, refs []model.SourceRef) (*string, error)
}

func (l Layout) Detect(ctx context.Context) (provider.Detection, error) {
	d := provider.Detection{DataDir: l.DataDir}
	if err := ctx.Err(); err != nil {
		return d, err
	}
	fi, err := os.Stat(l.Watch)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	d.Installed = fi.IsDir()
	if !d.Installed || l.Version == nil {
		return d, nil
	}
	refs, err := l.Discover(ctx)
	if err != nil {
		return d, err
	}
	d.Version, err = l.Version(ctx, refs)
	return d, err
}

func (l Layout) WatchRoots(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []string{l.Watch}, nil
}

func (l Layout) Discover(ctx context.Context) ([]model.SourceRef, error) {
	var refs []model.SourceRef
	for _, root := range l.Roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if path == root {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if d.IsDir() {
				if l.Descend != nil && !l.Descend(root, rel) {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() && l.Match(root, rel) {
				refs = append(refs, model.SourceRef{Agent: l.Agent, Path: path})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, path := range l.Files {
		if _, err := os.Stat(path); err == nil {
			refs = append(refs, model.SourceRef{Agent: l.Agent, Path: path})
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Path < refs[j].Path })
	return refs, nil
}

func (l Layout) SourceFor(path string) (model.SourceRef, bool) {
	path = filepath.Clean(path)
	for _, file := range l.Files {
		if path == file {
			return model.SourceRef{Agent: l.Agent, Path: path}, true
		}
	}
	if root, rel, ok := l.Rel(path); ok && l.Match(root, rel) {
		return model.SourceRef{Agent: l.Agent, Path: path}, true
	}
	return model.SourceRef{}, false
}

func (l Layout) Rel(path string) (root, rel string, ok bool) {
	path = filepath.Clean(path)
	for _, root := range l.Roots {
		rel, err := filepath.Rel(root, path)
		if err != nil || filepath.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return root, rel, true
	}
	return "", "", false
}

func (Layout) Fingerprint(ctx context.Context, ref model.SourceRef) (model.Fingerprint, error) {
	if err := ctx.Err(); err != nil {
		return model.Fingerprint{}, err
	}
	fi, err := os.Stat(ref.Path)
	if err != nil {
		return model.Fingerprint{}, err
	}
	return model.Fingerprint{Size: fi.Size(), ModTime: fi.ModTime()}, nil
}
