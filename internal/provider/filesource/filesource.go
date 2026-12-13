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

type Kind string

type File struct {
	Path string
	Kind Kind
}

type Layout struct {
	Agent   model.Agent
	DataDir string
	Watch   string
	Roots   []string
	Files   []File
	Descend func(root, rel string) bool
	Match   func(root, rel string) (Kind, bool)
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
			if _, ok := l.Match(root, rel); ok && d.Type().IsRegular() {
				refs = append(refs, model.SourceRef{Agent: l.Agent, Path: path})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, file := range l.Files {
		if _, err := os.Stat(file.Path); err == nil {
			refs = append(refs, model.SourceRef{Agent: l.Agent, Path: file.Path})
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Path < refs[j].Path })
	return refs, nil
}

func (l Layout) SourceFor(path string) (model.SourceRef, bool) {
	path = filepath.Clean(path)
	if _, ok := l.Classify(path); !ok {
		return model.SourceRef{}, false
	}
	return model.SourceRef{Agent: l.Agent, Path: path}, true
}

func (l Layout) Classify(path string) (Kind, bool) {
	path = filepath.Clean(path)
	for _, file := range l.Files {
		if path == file.Path {
			return file.Kind, true
		}
	}
	if root, rel, ok := l.Rel(path); ok {
		return l.Match(root, rel)
	}
	return "", false
}

func (l Layout) KindOf(ref model.SourceRef) (Kind, bool) {
	if ref.Agent != l.Agent || filepath.Clean(ref.Path) != ref.Path {
		return "", false
	}
	return l.Classify(ref.Path)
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
