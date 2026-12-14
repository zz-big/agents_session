package readview

import "asx/internal/store"

type NotFound string

func (e NotFound) Error() string { return string(e) + ": not found" }

func (NotFound) Unwrap() error { return store.ErrNotFound }
