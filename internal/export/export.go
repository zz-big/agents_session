// Package export formats a session as Markdown or JSON.
package export

import (
	"context"
	"errors"
	"fmt"
	"io"

	"asx/internal/model"
	"asx/internal/store"
)

type Format string

const (
	Markdown Format = "markdown"
	JSON     Format = "json"
)

// Write streams one session to w, reading its items page by page so that a
// large session is never held in memory at once.
func Write(ctx context.Context, w io.Writer, r store.Reader, key model.SessionKey, f Format) error {
	return fmt.Errorf("export: %s: %w", f, errors.ErrUnsupported) // TODO: implement
}
