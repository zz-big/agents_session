package sqlite

import "asx/internal/store"

type notFound string

func (e notFound) Error() string { return string(e) + ": not found" }

func (notFound) Unwrap() error { return store.ErrNotFound }
