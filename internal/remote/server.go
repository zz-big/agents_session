package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"asx/internal/model"
	"asx/internal/store"
)

type Authorize func(r *http.Request) error

type badRequest struct{ err error }

func (b badRequest) Error() string { return "decode request: " + b.err.Error() }
func (b badRequest) Unwrap() error { return b.err }

type Source struct {
	Reader   store.Reader
	Projects func() []string
}

type method func(ctx context.Context, src Source, body []byte) (any, error)

func route[Q, R any](call func(store.Reader, context.Context, Q) (R, error)) method {
	return func(ctx context.Context, src Source, body []byte) (any, error) {
		var q Q
		if err := json.Unmarshal(body, &q); err != nil {
			return nil, badRequest{err}
		}
		return call(src.Reader, ctx, q)
	}
}

func none[R any](call func(store.Reader, context.Context) (R, error)) method {
	return func(ctx context.Context, src Source, _ []byte) (any, error) { return call(src.Reader, ctx) }
}

var methods = map[string]method{
	"SourceState": route(func(r store.Reader, ctx context.Context, ref model.SourceRef) (sourceStateReply, error) {
		st, ok, err := r.SourceState(ctx, ref)
		return sourceStateReply{State: st, Found: ok}, err
	}),
	"Counts":        none(store.Reader.Counts),
	"SourceErrors":  route(store.Reader.SourceErrors),
	"ListSessions":  route(store.Reader.ListSessions),
	"GetSession":    route(store.Reader.GetSession),
	"ListItems":     route(store.Reader.ListItems),
	"GetAttachment": route(store.Reader.GetAttachment),
	"Search":        route(store.Reader.Search),
	"Stats": route(func(r store.Reader, ctx context.Context, q statsQuery) ([]store.StatsRow, error) {
		sq, err := q.query()
		if err != nil {
			return nil, err
		}
		return r.Stats(ctx, sq)
	}),
	"Diagnostics": route(store.Reader.Diagnostics),
	"Projects": func(ctx context.Context, src Source, _ []byte) (any, error) {
		return src.Projects(), ctx.Err()
	},
}

func Handler(src Source, authorize Authorize, replyFailed func(error)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+storePath+"{method}", func(w http.ResponseWriter, req *http.Request) {
		if err := respond(w, req, src, authorize); err != nil {
			replyFailed(fmt.Errorf("%s: %w", req.PathValue("method"), err))
		}
	})
	return mux
}

func respond(w http.ResponseWriter, req *http.Request, src Source, authorize Authorize) error {
	if err := authorize(req); err != nil {
		return write(w, http.StatusForbidden, nil, err)
	}
	m, ok := methods[req.PathValue("method")]
	if !ok {
		return write(w, http.StatusNotFound, nil, fmt.Errorf("unknown method %q: %w", req.PathValue("method"), errors.ErrUnsupported))
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, maxRequestBytes))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return write(w, http.StatusRequestEntityTooLarge, nil, err)
	case err != nil:
		return write(w, http.StatusBadRequest, nil, fmt.Errorf("read request: %w", err))
	}
	result, err := m(req.Context(), src, body)
	var bad badRequest
	switch {
	case errors.As(err, &bad):
		return write(w, http.StatusBadRequest, nil, err)
	case err != nil:
		return write(w, http.StatusOK, nil, err)
	}
	return write(w, http.StatusOK, result, nil)
}

func write(w http.ResponseWriter, status int, result any, err error) error {
	rep := reply{Result: result}
	if err != nil {
		rep = reply{Error: err.Error(), Kind: kindOf(err)}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(rep)
}
