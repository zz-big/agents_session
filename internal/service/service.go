package service

import (
	"context"

	"asx/internal/capture"
)

type Control struct {
	e *capture.Engine
}

func NewControl(e *capture.Engine) *Control { return &Control{e: e} }

func (c *Control) Status() capture.Status                      { return c.e.Status() }
func (c *Control) Changes(ctx context.Context) <-chan struct{} { return c.e.Changes(ctx) }
func (c *Control) Pause()                                      { c.e.Pause() }
func (c *Control) Resume()                                     { c.e.Resume() }
func (c *Control) ReconcileNow()                               { c.e.ReconcileNow() }
