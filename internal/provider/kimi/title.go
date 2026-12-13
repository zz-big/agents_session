package kimi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
)

const (
	titleKind        = "conversation-title"
	conversationKind = "conversation"
	maxTitleRunBytes = 1 << 20
)

var titleRunFiles = []string{"state.json", filepath.Join("agents", "main", "wire.jsonl")}

func titleRuns(project string) ([]string, error) {
	entries, err := os.ReadDir(project)
	if err != nil {
		return nil, err
	}
	var runs []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), titleRunPrefix) {
			runs = append(runs, filepath.Join(project, e.Name()))
		}
	}
	return runs, nil
}

func generatedTitle(project, conversationKey string, ref model.SourceRef, b *model.Batch) (*model.SessionTitle, error) {
	runs, err := titleRuns(project)
	if err != nil {
		return nil, err
	}
	var best *model.SessionTitle
	for _, dir := range runs {
		state, _, err := readState(dir)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, provider.ErrBroken) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if state.Custom.SessionKind != titleKind || state.Custom.RunID != conversationKey {
			continue
		}
		text, at, err := titleText(filepath.Join(dir, titleRunFiles[1]))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case errors.Is(err, errTitleRun):
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: "title_run:" + filepath.Base(dir), Code: model.DiagnosticBadRecord, Message: err.Error()})
			continue
		case err != nil:
			return nil, err
		}
		if text != "" && (best == nil || laterOrEqual(at, best.UpdatedAt)) {
			best = &model.SessionTitle{Title: text, UpdatedAt: at}
		}
	}
	return best, nil
}

func laterOrEqual(a, b *time.Time) bool {
	switch {
	case a == nil:
		return b == nil
	case b == nil:
		return true
	}
	return !a.Before(*b)
}

func titleRunStamp(ctx context.Context, project string) (string, error) {
	runs, err := titleRuns(project)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, dir := range runs {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		for _, name := range titleRunFiles {
			fmt.Fprintf(h, "%s/%s:", filepath.Base(dir), name)
			info, err := os.Stat(filepath.Join(dir, name))
			switch {
			case errors.Is(err, fs.ErrNotExist):
				h.Write([]byte("-\n"))
			case err != nil:
				return "", err
			default:
				h.Write([]byte(strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10) + "\n"))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:12]), nil
}

var errTitleRun = errors.New("kimi: unreadable title run")

func titleText(path string) (string, *time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxTitleRunBytes+1))
	if err != nil {
		return "", nil, err
	}
	if len(data) > maxTitleRunBytes {
		return "", nil, fmt.Errorf("%w: exceeds %d bytes", errTitleRun, maxTitleRunBytes)
	}
	var parts []string
	var at *time.Time
	for _, line := range strings.Split(string(data), "\n") {
		r, _, ok := decodeRecord([]byte(line))
		if !ok {
			continue
		}
		switch {
		case r.Type == "turn.prompt":
			parts, at = nil, nil
		case r.Type == loopEvent && r.Event.Type == "content.part" && r.Event.Part != nil && r.Event.Part.Type == "text":
			parts = append(parts, r.Event.Part.Text)
			at = recordTime(r.Time)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "")), at, nil
}

func (p *Provider) Inventory(ctx context.Context) (provider.Inventory, error) {
	inv, err := p.Layout.Inventory(ctx)
	if err != nil {
		return provider.Inventory{}, err
	}
	stamps := map[string]string{}
	for i, u := range inv.Units {
		if u.Mode != provider.Annotation {
			continue
		}
		project := projectOf(u.Ref.Path)
		stamp, ok := stamps[project]
		if !ok {
			if stamp, err = titleRunStamp(ctx, project); err != nil {
				return provider.Inventory{}, err
			}
			stamps[project] = stamp
		}
		inv.Units[i].Fingerprint = withTitleRuns(u.Fingerprint, stamp)
	}
	return inv, nil
}

func (p *Provider) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	u, err := p.Layout.Stat(ctx, ref)
	if err != nil || u.Mode != provider.Annotation {
		return u, err
	}
	stamp, err := titleRunStamp(ctx, projectOf(ref.Path))
	if err != nil {
		return provider.Unit{}, err
	}
	u.Fingerprint = withTitleRuns(u.Fingerprint, stamp)
	return u, nil
}

func (p *Provider) Route(path string) provider.Route {
	if r := p.Layout.Route(path); len(r.Refs) > 0 {
		return r
	}
	project, ok := p.titleRunProject(path)
	if !ok {
		return provider.Route{}
	}
	entries, err := os.ReadDir(project)
	if err != nil {
		return provider.Route{}
	}
	var r provider.Route
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), titleRunPrefix) {
			continue
		}
		r.Refs = append(r.Refs, model.SourceRef{Agent: Agent, Path: filepath.Join(project, e.Name(), "state.json")})
	}
	return r
}

func (p *Provider) titleRunProject(path string) (string, bool) {
	rel, err := filepath.Rel(p.sessions, filepath.Clean(path))
	if err != nil {
		return "", false
	}
	parts := strings.SplitN(rel, string(filepath.Separator), 3)
	if len(parts) != 3 || parts[0] == "" || parts[0] == ".." || !strings.HasPrefix(parts[1], titleRunPrefix) || !slices.Contains(titleRunFiles, parts[2]) {
		return "", false
	}
	return filepath.Join(p.sessions, parts[0]), true
}

func projectOf(statePath string) string { return filepath.Dir(filepath.Dir(statePath)) }

func withTitleRuns(f model.Fingerprint, stamp string) model.Fingerprint {
	return f + model.Fingerprint("|title-runs:"+stamp)
}
