// Package export formats a session as Markdown or JSON.
package export

import (
	"errors"
	"fmt"
	"io"

	"asx/internal/store"
)

type Format string

const (
	Markdown Format = "markdown"
	JSON     Format = "json"
)

func Write(w io.Writer, d store.SessionDetail, f Format) error {
	return fmt.Errorf("export: %s: %w", f, errors.ErrUnsupported) // TODO: implement
}
