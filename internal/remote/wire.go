package remote

import (
	"context"
	"errors"

	"asx/internal/store"
)

const storePath = "/v1/store/"

const maxRequestBytes = 1 << 20

type reply struct {
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	Kind   string `json:"kind,omitempty"`
}

type sourceStateReply struct {
	State store.SourceState
	Found bool
}

var errorKinds = []struct {
	kind string
	err  error
}{
	{"not_found", store.ErrNotFound},
	{"invalid_cursor", store.ErrInvalidCursor},
	{"unsupported", errors.ErrUnsupported},
	{"canceled", context.Canceled},
	{"deadline", context.DeadlineExceeded},
	{"forbidden", ErrForbidden},
}

var ErrForbidden = errors.New("not allowed")

var ErrUnknownDevice = errors.New("no such device")

var ErrUnreachable = errors.New("host unreachable")

func kindOf(err error) string {
	for _, k := range errorKinds {
		if errors.Is(err, k.err) {
			return k.kind
		}
	}
	return ""
}

type hostError struct {
	host string
	msg  string
	kind error
}

func (e hostError) Error() string { return e.host + ": " + e.msg }

func (e hostError) Unwrap() error { return e.kind }

func errorFrom(host, kind, msg string) error {
	for _, k := range errorKinds {
		if k.kind == kind {
			return hostError{host: host, msg: msg, kind: k.err}
		}
	}
	return hostError{host: host, msg: msg}
}
