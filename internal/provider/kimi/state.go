package kimi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
)

const maxStateBytes = 1 << 20

type sessionState struct {
	Title         string          `json:"title"`
	IsCustomTitle bool            `json:"isCustomTitle"`
	UpdatedAt     json.RawMessage `json:"updatedAt"`
	WorkDir       string          `json:"workDir"`
	Cwd           string          `json:"cwd"`
	Custom        struct {
		SessionKind     string `json:"sessionKind"`
		ConversationKey string `json:"conversationKey"`
		RunID           string `json:"runId"`
	} `json:"custom"`
}

func (s sessionState) dir() string {
	if s.WorkDir != "" {
		return s.WorkDir
	}
	return s.Cwd
}

func readState(dir string) (sessionState, []byte, error) {
	f, err := os.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		return sessionState{}, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	if err != nil {
		return sessionState{}, nil, err
	}
	if len(data) > maxStateBytes {
		return sessionState{}, data, fmt.Errorf("kimi: session state exceeds %d bytes: %w", maxStateBytes, provider.ErrBroken)
	}
	if !json.Valid(data) {
		return sessionState{}, data, fmt.Errorf("kimi: session state is not JSON: %w", provider.ErrBroken)
	}
	var s sessionState
	if err := json.Unmarshal(data, &s); err != nil {
		return sessionState{}, data, fmt.Errorf("kimi: unexpected session state: %v: %w", err, provider.ErrBroken)
	}
	return s, data, nil
}

func (s sessionState) customTitle() (string, bool) {
	title := strings.TrimSpace(s.Title)
	return title, s.Custom.SessionKind != titleKind && s.IsCustomTitle && title != ""
}

func (p *Provider) parseState(ctx context.Context, ref model.SourceRef) (provider.ParseResult, error) {
	s, ok := p.source(ref)
	if !ok || s.kind != stateSource {
		return provider.ParseResult{}, fmt.Errorf("kimi: invalid state source %s: %w", ref.Path, provider.ErrBroken)
	}
	state, data, err := readState(s.dir)
	var b model.Batch
	switch {
	case data != nil && err != nil:
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: "state", Code: model.DiagnosticBadRecord, Message: err.Error()})
		return provider.ParseResult{Batch: b}, nil
	case err != nil:
		return provider.ParseResult{}, err
	}
	key := model.SessionKey{Agent: Agent, NativeID: s.id}
	if title, ok := state.customTitle(); ok {
		b.Titles = append(b.Titles, model.SessionTitle{Session: key, Title: title, UpdatedAt: recordTime(state.UpdatedAt)})
		return provider.ParseResult{Batch: b}, nil
	}
	if state.Custom.SessionKind != conversationKind || state.Custom.ConversationKey == "" {
		return provider.ParseResult{Batch: b}, nil
	}
	title, err := generatedTitle(filepath.Dir(s.dir), state.Custom.ConversationKey, ref, &b)
	if err != nil {
		return provider.ParseResult{}, err
	}
	if title != nil {
		title.Session = key
		b.Titles = append(b.Titles, *title)
	}
	return provider.ParseResult{Batch: b}, nil
}

func (p *Provider) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if err := ctx.Err(); err != nil {
		return provider.SourceProject{}, err
	}
	s, ok := p.source(ref)
	if !ok || s.kind != wireSource {
		return provider.SourceProject{}, fmt.Errorf("kimi: %w: not a session transcript", provider.ErrProjectUnknown)
	}
	state, _, err := readState(s.dir)
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("kimi: %w: %w", provider.ErrProjectUnknown, err)
	}
	if state.Custom.SessionKind == titleKind {
		return provider.SourceProject{}, fmt.Errorf("kimi: %w: %s is a title run", provider.ErrProjectUnknown, s.id)
	}
	project := provider.SourceProject{Session: model.SessionKey{Agent: Agent, NativeID: s.id}, Cwd: state.dir()}
	if err := project.Check(Agent); err != nil {
		return provider.SourceProject{}, err
	}
	return project, nil
}
