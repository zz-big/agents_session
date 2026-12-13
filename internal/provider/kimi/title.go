package kimi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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

func (p *Provider) parseTitle(ctx context.Context, ref model.SourceRef, s sessionPath) (provider.ParseResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
	}
	var b model.Batch
	bad := func(code model.DiagnosticCode, message string) (provider.ParseResult, error) {
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: "title", Code: code, Message: message})
		return provider.ParseResult{Batch: b}, nil
	}
	state, data, err := readState(s.dir)
	switch {
	case data != nil && err != nil:
		return bad(model.DiagnosticBadRecord, err.Error())
	case err != nil:
		return provider.ParseResult{}, err
	case state.Custom.SessionKind != titleKind:
		return bad(model.DiagnosticIdentityConflict, fmt.Sprintf("session kind %q is not a title run", state.Custom.SessionKind))
	case state.Custom.RunID == "":
		return bad(model.DiagnosticBadRecord, "title run names no conversation")
	}
	conversation, err := conversationOf(filepath.Dir(s.dir), state.Custom.RunID)
	if err != nil {
		return provider.ParseResult{}, err
	}
	if conversation == "" {
		return provider.ParseResult{Batch: b}, nil
	}
	title, at, err := titleText(ref.Path)
	if errors.Is(err, errTitleRun) {
		return bad(model.DiagnosticBadRecord, err.Error())
	}
	if err != nil {
		return provider.ParseResult{}, err
	}
	if title != "" {
		b.Titles = append(b.Titles, model.SessionTitle{Session: model.SessionKey{Agent: Agent, NativeID: conversation}, Title: title, UpdatedAt: at})
	}
	return provider.ParseResult{Batch: b}, nil
}

func conversationOf(project, key string) (string, error) {
	entries, err := os.ReadDir(project)
	if err != nil {
		return "", err
	}
	var found []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), titleRunPrefix) {
			continue
		}
		state, _, err := readState(filepath.Join(project, e.Name()))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, provider.ErrBroken) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, custom := state.customTitle(); !custom && state.Custom.SessionKind == conversationKind && state.Custom.ConversationKey == key {
			found = append(found, e.Name())
		}
	}
	if len(found) != 1 {
		return "", nil
	}
	return found[0], nil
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
