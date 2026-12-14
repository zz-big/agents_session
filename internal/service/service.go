package service

import (
	"context"
	"io"

	"asx/internal/capture"
	"asx/internal/export"
	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/store"
)

type Sessions struct {
	r store.Reader
}

func NewSessions(r store.Reader) *Sessions { return &Sessions{r: r} }

func (s *Sessions) Counts(ctx context.Context) (store.Counts, error) { return s.r.Counts(ctx) }

func (s *Sessions) SourceErrors(ctx context.Context, limit int) ([]store.SourceError, error) {
	return s.r.SourceErrors(ctx, limit)
}

func (s *Sessions) List(ctx context.Context, q store.SessionQuery) (store.SessionPage, error) {
	return s.r.ListSessions(ctx, q)
}

func (s *Sessions) Get(ctx context.Context, key model.SessionKey) (store.SessionDetail, error) {
	return s.r.GetSession(ctx, key)
}

func (s *Sessions) Items(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	return s.r.ListItems(ctx, q)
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
	return export.Write(ctx, w, s.r, key, f)
}

func (s *Sessions) Read(ctx context.Context, w io.Writer, keys []model.SessionKey, o readview.Options) error {
	return readview.Write(ctx, w, s.r, keys, o)
}

type Control struct {
	e *capture.Engine
}

func NewControl(e *capture.Engine) *Control { return &Control{e: e} }

func (c *Control) Status() capture.Status                      { return c.e.Status() }
func (c *Control) Changes(ctx context.Context) <-chan struct{} { return c.e.Changes(ctx) }
func (c *Control) Pause()                                      { c.e.Pause() }
func (c *Control) Resume()                                     { c.e.Resume() }
func (c *Control) ReconcileNow()                               { c.e.ReconcileNow() }
