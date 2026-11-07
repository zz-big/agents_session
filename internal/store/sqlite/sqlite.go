// Package sqlite implements store on SQLite (WAL, FTS5 trigram).
package sqlite

import (
	"errors"
	"fmt"

	"asx/internal/store"
)

type Mode int

const (
	ReadWrite Mode = iota // app process only
	ReadOnly              // CLI, MCP
)

// Open creates and upgrades the schema in ReadWrite mode only.
func Open(path string, mode Mode) (store.Store, error) {
	return nil, fmt.Errorf("store/sqlite: open %s: %w", path, errors.ErrUnsupported) // TODO: implement
}
