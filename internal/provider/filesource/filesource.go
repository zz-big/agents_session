package filesource

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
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
	Mode    func(Kind) provider.Mode
	Version func(ctx context.Context, refs []model.SourceRef) (*string, error)
	Sources map[Kind]linefile.Source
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
			if !ok || !d.Type().IsRegular() {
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
	if _, ok := l.Classify(path); !ok {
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
	if l.Mode == nil {
		return provider.Incremental
	}
	return l.Mode(kind)
}

func fingerprint(info fs.FileInfo) model.Fingerprint {
	return model.Fingerprint(strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10))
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
	if ref.Agent != l.Agent || ref.Unit != "" || filepath.Clean(ref.Path) != ref.Path {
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

func (l Layout) source(ref model.SourceRef) (Kind, linefile.Source, bool) {
	kind, ok := l.KindOf(ref)
	if !ok {
		return "", nil, false
	}
	src, ok := l.Sources[kind]
	return kind, src, ok
}

func (l Layout) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
	}
	_, src, ok := l.source(ref)
	if !ok {
		return provider.ParseResult{}, fmt.Errorf("%s: invalid source %s: %w", l.Agent, ref.Path, provider.ErrBroken)
	}
	return src.Parse(ctx, ref, cur, lim)
}

func (l Layout) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if err := ctx.Err(); err != nil {
		return provider.SourceProject{}, err
	}
	kind, src, ok := l.source(ref)
	if !ok || l.modeOf(kind) == provider.Annotation {
		return provider.SourceProject{}, fmt.Errorf("%s: %w: not a session source: %s", l.Agent, provider.ErrProjectUnknown, ref.Path)
	}
	project, err := src.Identify(ctx, ref)
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("%s: project metadata: %w", l.Agent, err)
	}
	return project, nil
}

func (l Layout) CatalogFor(ref model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	_, src, ok := l.source(ref)
	if !ok {
		return linefile.Catalog{}, nil, false
	}
	return src.Catalog(ref.Path)
}

func (l Layout) Catalogs() []linefile.Catalog {
	kinds := make([]Kind, 0, len(l.Sources))
	for kind := range l.Sources {
		kinds = append(kinds, kind)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	seen := map[uintptr]bool{}
	var out []linefile.Catalog
	for _, kind := range kinds {
		c, _, ok := l.Sources[kind].Catalog("")
		if !ok {
			continue
		}
		if id := reflect.ValueOf(c.Roles).Pointer(); !seen[id] {
			seen[id] = true
			out = append(out, c)
		}
	}
	return out
}

type Whole func(ctx context.Context, ref model.SourceRef) (provider.ParseResult, error)

func (w Whole) Parse(ctx context.Context, ref model.SourceRef, _ model.Cursor, _ provider.Limits) (provider.ParseResult, error) {
	return w(ctx, ref)
}

func (Whole) Identify(_ context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	return provider.SourceProject{}, fmt.Errorf("%w: whole-file source %s has no project", provider.ErrProjectUnknown, ref.Path)
}

func (Whole) Catalog(string) (linefile.Catalog, linefile.Decoder, bool) {
	return linefile.Catalog{}, nil, false
}
