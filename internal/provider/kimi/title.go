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
