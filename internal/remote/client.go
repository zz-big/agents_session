package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"

	"asx/internal/model"
	"asx/internal/store"
)

type Client struct {
	base string
	http *http.Client
}

var _ store.Reader = (*Client)(nil)

func NewClient(base string, hc *http.Client) *Client {
	return &Client{base: strings.TrimSuffix(base, "/"), http: hc}
}

func call[R any](ctx context.Context, c *Client, method string, arg any) (R, error) {
	var zero R
	body, err := json.Marshal(arg)
	if err != nil {
		return zero, fmt.Errorf("remote: encode %s: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+storePath+method, bytes.NewReader(body))
	if err != nil {
		return zero, fmt.Errorf("remote: %s: %w", method, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, unreachableOf(c.host(), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return zero, fmt.Errorf("remote: read %s: %w", method, err)
	}
	var rep struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
		Kind   string          `json:"kind"`
	}
	if err := json.Unmarshal(data, &rep); err != nil || resp.StatusCode != http.StatusOK && rep.Error == "" {
		return zero, Unreachable{Host: c.host(), Reason: NotFound, detail: "got " + resp.Status + " from something that is not asx"}
	}
	if rep.Error != "" || resp.StatusCode != http.StatusOK {
		return zero, errorFrom(c.host(), rep.Kind, rep.Error)
	}
	var out R
	if len(rep.Result) > 0 {
		if err := json.Unmarshal(rep.Result, &out); err != nil {
			return zero, fmt.Errorf("remote: decode %s: %w", method, err)
		}
	}
	return out, nil
}

func (c *Client) SourceState(ctx context.Context, ref model.SourceRef) (store.SourceState, bool, error) {
	r, err := call[sourceStateReply](ctx, c, "SourceState", ref)
	return r.State, r.Found, err
}

func (c *Client) Counts(ctx context.Context) (store.Counts, error) {
	return call[store.Counts](ctx, c, "Counts", nil)
}

func (c *Client) SourceErrors(ctx context.Context, limit int) ([]store.SourceError, error) {
	return call[[]store.SourceError](ctx, c, "SourceErrors", limit)
}

func (c *Client) ListSessions(ctx context.Context, q store.SessionQuery) (store.SessionPage, error) {
	return call[store.SessionPage](ctx, c, "ListSessions", q)
}

func (c *Client) GetSession(ctx context.Context, key model.SessionKey) (store.SessionDetail, error) {
	return call[store.SessionDetail](ctx, c, "GetSession", key)
}

func (c *Client) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	return call[store.ItemPage](ctx, c, "ListItems", q)
}

func (c *Client) GetAttachment(ctx context.Context, key store.AttachmentKey) (model.Attachment, error) {
	return call[model.Attachment](ctx, c, "GetAttachment", key)
}

func (c *Client) Search(ctx context.Context, q store.SearchQuery) (store.SearchPage, error) {
	return call[store.SearchPage](ctx, c, "Search", q)
}

func (c *Client) Stats(ctx context.Context, q store.StatsQuery) ([]store.StatsRow, error) {
	w, err := statsQueryOf(q)
	if err != nil {
		return nil, err
	}
	return call[[]store.StatsRow](ctx, c, "Stats", w)
}

func (c *Client) Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error) {
	return call[[]model.Diagnostic](ctx, c, "Diagnostics", limit)
}

func (c *Client) Projects(ctx context.Context) ([]string, error) {
	return call[[]string](ctx, c, "Projects", nil)
}

type Reason int

const (
	NotFound Reason = iota
	NoAnswer
	NotServing
)

type Unreachable struct {
	Host   string
	Reason Reason
	detail string
}

func (e Unreachable) Error() string {
	switch e.Reason {
	case NoAnswer:
		return e.Host + " does not answer"
	case NotServing:
		return e.Host + " is online but not serving asx"
	}
	return "cannot reach " + e.Host + ": " + e.detail
}

func (Unreachable) Unwrap() error { return ErrUnreachable }

func (c *Client) host() string {
	return strings.TrimPrefix(strings.TrimPrefix(c.base, "http://"), "https://")
}

func unreachableOf(host string, err error) Unreachable {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return Unreachable{Host: host, Reason: NotFound, detail: "no machine with this name"}
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return Unreachable{Host: host, Reason: NotServing}
	}
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() || errors.Is(err, os.ErrDeadlineExceeded) {
		return Unreachable{Host: host, Reason: NoAnswer}
	}
	return Unreachable{Host: host, Reason: NotFound, detail: err.Error()}
}
