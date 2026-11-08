// Package service is the only data entry point for the app and the CLI.
package service

import (
	"context"
	"io"

	"asx/internal/capture"
	"asx/internal/export"
	"asx/internal/model"
	"asx/internal/store"
)

// Sessions needs only a store.Reader, so the CLI works without the app.
type Sessions struct {
	r store.Reader
}

func NewSessions(r store.Reader) *Sessions { return &Sessions{r: r} }

func (s *Sessions) Sources(ctx context.Context) ([]store.SourceState, error) {
	return s.r.ListSources(ctx)
}

func (s *Sessions) List(ctx context.Context, f store.SessionFilter) ([]store.SessionSummary, error) {
	return s.r.ListSessions(ctx, f)
}

func (s *Sessions) Get(ctx context.Context, key model.SessionKey) (store.SessionDetail, error) {
	return s.r.GetSession(ctx, key)
}

func (s *Sessions) Search(ctx context.Context, q store.SearchQuery) (store.SearchPage, error) {
	return s.r.Search(ctx, q)
}

func (s *Sessions) Stats(ctx context.Context, q store.StatsQuery) ([]store.StatsRow, error) {
	return s.r.Stats(ctx, q)
}

func (s *Sessions) Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error) {
	return s.r.Diagnostics(ctx, limit)
}

func (s *Sessions) Export(ctx context.Context, w io.Writer, key model.SessionKey, f export.Format) error {
	d, err := s.r.GetSession(ctx, key)
	if err != nil {
		return err
	}
	return export.Write(w, d, f)
}

// Control is available in the app process only.
type Control struct {
	e *capture.Engine
}

func NewControl(e *capture.Engine) *Control { return &Control{e: e} }

func (c *Control) Status() capture.Status { return c.e.Status() }
func (c *Control) Pause()                 { c.e.Pause() }
func (c *Control) Resume()                { c.e.Resume() }
func (c *Control) ReconcileNow()          { c.e.ReconcileNow() }
