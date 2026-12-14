package filesource

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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
	Sources map[Kind]Source
}

func (l Layout) installed(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	fi, err := os.Stat(l.Watch)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && fi.IsDir(), err
}

func (l Layout) Detect(ctx context.Context) (provider.Detection, error) {
	d := provider.Detection{DataDir: l.DataDir}
	var err error
	if d.Installed, err = l.installed(ctx); err != nil || !d.Installed || l.Version == nil {
		return d, err
	}
	refs, err := l.refs(ctx)
	if err != nil {
		return d, err
	}
	d.Version, err = l.Version(ctx, refs)
	return d, err
}

func (l Layout) Inventory(ctx context.Context) (provider.Inventory, error) {
	ok, err := l.installed(ctx)
	if err != nil || !ok {
		return provider.Inventory{}, err
	}
	var units []provider.Unit
	err = l.walk(ctx, func(path string, kind Kind, info fs.FileInfo) {
		units = append(units, provider.Unit{Ref: model.SourceRef{Agent: l.Agent, Path: path}, Mode: l.modeOf(kind), Fingerprint: fingerprint(info), Modified: info.ModTime()})
	})
	if err != nil {
		return provider.Inventory{}, err
	}
	return provider.Inventory{Units: units, Watch: []string{l.Watch}}, nil
}

func (l Layout) refs(ctx context.Context) ([]model.SourceRef, error) {
	var refs []model.SourceRef
	err := l.walk(ctx, func(path string, _ Kind, _ fs.FileInfo) {
		refs = append(refs, model.SourceRef{Agent: l.Agent, Path: path})
	})
	return refs, err
}

func (l Layout) walk(ctx context.Context, visit func(path string, kind Kind, info fs.FileInfo)) error {
	type found struct {
		path string
		kind Kind
		info fs.FileInfo
	}
	var all []found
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
			kind, ok := l.Match(root, rel)
			if !ok || !l.registered(kind) || !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			all = append(all, found{path, kind, info})
			return nil
		})
		if err != nil {
			return err
		}
	}
	for _, file := range l.Files {
		if !l.registered(file.Kind) {
			continue
		}
		info, err := os.Stat(file.Path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		all = append(all, found{file.Path, file.Kind, info})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].path < all[j].path })
	for _, f := range all {
		visit(f.path, f.kind, f.info)
	}
	return nil
}

func (l Layout) Route(path string) provider.Route {
	path = filepath.Clean(path)
	if _, ok := l.classify(path); !ok {
		return provider.Route{}
	}
	return provider.Route{Refs: []model.SourceRef{{Agent: l.Agent, Path: path}}}
}

func (l Layout) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	if err := ctx.Err(); err != nil {
		return provider.Unit{}, err
	}
	kind, ok := l.KindOf(ref)
	if !ok {
		return provider.Unit{}, fmt.Errorf("%s: not a source: %s: %w", l.Agent, ref.Path, provider.ErrBroken)
	}
	info, err := os.Stat(ref.Path)
	if err != nil {
		return provider.Unit{}, err
	}
	return provider.Unit{Ref: ref, Mode: l.modeOf(kind), Fingerprint: fingerprint(info), Modified: info.ModTime()}, nil
}

func (l Layout) modeOf(kind Kind) provider.Mode {
	if m := l.Sources[kind].Mode; m != 0 {
		return m
	}
	return provider.Incremental
}

func fingerprint(info fs.FileInfo) model.Fingerprint {
	return model.Fingerprint(strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10))
}

func (l Layout) classify(path string) (Kind, bool) {
	path = filepath.Clean(path)
	for _, file := range l.Files {
		if path == file.Path {
			return file.Kind, l.registered(file.Kind)
		}
	}
	root, rel, ok := l.Rel(path)
	if !ok {
		return "", false
	}
	kind, ok := l.Match(root, rel)
	return kind, ok && l.registered(kind)
}

func (l Layout) KindOf(ref model.SourceRef) (Kind, bool) {
	if ref.Agent != l.Agent || ref.Unit != "" || filepath.Clean(ref.Path) != ref.Path {
		return "", false
	}
	return l.classify(ref.Path)
}

func (l Layout) Rel(path string) (root, rel string, ok bool) {
	for _, root := range l.Roots {
		if rel, ok := Under(root, path); ok {
			return root, rel, true
		}
	}
	return "", "", false
}

func (l Layout) Locate(ref model.SourceRef) (kind Kind, rel string, ok bool) {
	if kind, ok = l.KindOf(ref); !ok {
		return "", "", false
	}
	_, rel, _ = l.Rel(ref.Path)
	return kind, rel, true
}

func Under(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, filepath.Clean(path))
	if err != nil || filepath.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}
