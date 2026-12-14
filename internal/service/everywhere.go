package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/store"
)

type Machine struct {
	Name   string
	Reader store.Reader
}

type MachineError struct {
	Machine string
	Err     error
}

func (e MachineError) Error() string { return fmt.Sprintf("%s: %v", e.Machine, e.Err) }
func (e MachineError) Unwrap() error { return e.Err }

type Placed[T any] struct {
	Machine string
	Value   T
}

type MergedPage[T any] struct {
	Items  []Placed[T]
	Next   string
	Failed []MachineError
}

var ErrRelevanceAcrossMachines = errors.New("relevance is not comparable across machines; sort by time")

func ListEverywhere(ctx context.Context, machines []Machine, q store.SessionQuery) (MergedPage[store.SessionSummary], error) {
	fetch := func(ctx context.Context, r store.Reader, cursor string, limit int) ([]store.SessionSummary, string, error) {
		page, err := r.ListSessions(ctx, store.SessionQuery{Filter: q.Filter, Limit: limit, Cursor: cursor})
		return page.Sessions, page.Next, err
	}
	return merge(ctx, machines, q, q.Cursor, store.PageSize(q.Limit), fetch, func(a, b store.SessionSummary) bool { return newer(a.Session, b.Session) })
}

func SearchEverywhere(ctx context.Context, machines []Machine, q store.SearchQuery) (MergedPage[store.SearchHit], error) {
	if q.Sort == store.SortRelevance {
		return MergedPage[store.SearchHit]{}, ErrRelevanceAcrossMachines
	}
	fetch := func(ctx context.Context, r store.Reader, cursor string, limit int) ([]store.SearchHit, string, error) {
		page, err := r.Search(ctx, store.SearchQuery{Text: q.Text, Fields: q.Fields, Filter: q.Filter, Sort: q.Sort, Limit: limit, Cursor: cursor})
		return page.Hits, page.Next, err
	}
	return merge(ctx, machines, q, q.Cursor, store.PageSize(q.Limit), fetch, func(a, b store.SearchHit) bool { return newer(a.Session, b.Session) })
}

func newer(a, b model.Session) bool {
	switch {
	case a.LastActiveAt == nil || b.LastActiveAt == nil:
		if (a.LastActiveAt == nil) != (b.LastActiveAt == nil) {
			return b.LastActiveAt == nil
		}
	case !a.LastActiveAt.Equal(*b.LastActiveAt):
		return a.LastActiveAt.After(*b.LastActiveAt)
	}
	if a.Key.Agent != b.Key.Agent {
		return a.Key.Agent < b.Key.Agent
	}
	return a.Key.NativeID < b.Key.NativeID
}

type machineCursor struct {
	Cursor string `json:"c,omitempty"`
	Skip   int    `json:"s,omitempty"`
}

type fetched[T any] struct {
	items []T
	next  string
	at    machineCursor
	err   error
}

func merge[T any](ctx context.Context, machines []Machine, q store.PagedQuery, cursor string, limit int,
	fetch func(context.Context, store.Reader, string, int) ([]T, string, error), before func(a, b T) bool) (MergedPage[T], error) {
	state := map[string]machineCursor{}
	if cursor == "" {
		for _, m := range machines {
			state[m.Name] = machineCursor{}
		}
	} else if err := store.DecodeCursor(q, cursor, &state); err != nil {
		return MergedPage[T]{}, err
	}
	pages := make([]fetched[T], len(machines))
	var wg sync.WaitGroup
	for i, m := range machines {
		at, ok := state[m.Name]
		if !ok {
			pages[i].err = errDone
			continue
		}
		wg.Go(func() {
			items, next, err := fetch(ctx, m.Reader, at.Cursor, min(store.MaxPageSize, at.Skip+limit))
			if err == nil && at.Skip > len(items) {
				err = fmt.Errorf("%w: skips past its page", store.ErrInvalidCursor)
			}
			if err == nil {
				items = items[at.Skip:]
			}
			pages[i] = fetched[T]{items: items, next: next, at: at, err: err}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return MergedPage[T]{}, err
	}
	var out MergedPage[T]
	for i, p := range pages {
		if p.err != nil && !errors.Is(p.err, errDone) {
			out.Failed = append(out.Failed, MachineError{Machine: machines[i].Name, Err: p.err})
		}
	}
	used := make([]int, len(pages))
	for len(out.Items) < limit {
		pick := -1
		for i, p := range pages {
			if p.err != nil {
				continue
			}
			if used[i] == len(p.items) {
				if p.next != "" {
					pick = -2
					break
				}
				continue
			}
			if pick < 0 || before(p.items[used[i]], pages[pick].items[used[pick]]) {
				pick = i
			}
		}
		if pick < 0 {
			break
		}
		out.Items = append(out.Items, Placed[T]{Machine: machines[pick].Name, Value: pages[pick].items[used[pick]]})
		used[pick]++
	}
	next := map[string]machineCursor{}
	for i, p := range pages {
		switch {
		case p.err != nil:
		case used[i] < len(p.items):
			next[machines[i].Name] = machineCursor{Cursor: p.at.Cursor, Skip: p.at.Skip + used[i]}
		case p.next != "":
			next[machines[i].Name] = machineCursor{Cursor: p.next}
		}
	}
	if len(next) > 0 {
		out.Next = store.EncodeCursor(q, next)
	}
	return out, nil
}

var errDone = errors.New("no more results")

func Locate(ctx context.Context, machines []Machine, key model.SessionKey) (string, []MachineError, error) {
	errs := make([]error, len(machines))
	var wg sync.WaitGroup
	for i, m := range machines {
		wg.Go(func() { _, errs[i] = m.Reader.GetSession(ctx, key) })
	}
	wg.Wait()
	var failed []MachineError
	for i, err := range errs {
		if err == nil {
			return machines[i].Name, nil, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			failed = append(failed, MachineError{Machine: machines[i].Name, Err: err})
		}
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	return "", failed, readview.NotFound("session " + string(key.Agent) + "/" + key.NativeID)
}

func LatestEverywhere(ctx context.Context, machines []Machine, filter store.SessionFilter, n int) (Placed[model.SessionKey], []MachineError, error) {
	page, err := ListEverywhere(ctx, machines, store.SessionQuery{Filter: filter, Limit: n + 1})
	if err != nil {
		return Placed[model.SessionKey]{}, nil, err
	}
	for len(page.Items) <= n && page.Next != "" {
		more, err := ListEverywhere(ctx, machines, store.SessionQuery{Filter: filter, Limit: n + 1 - len(page.Items), Cursor: page.Next})
		if err != nil {
			return Placed[model.SessionKey]{}, nil, err
		}
		page.Items, page.Next, page.Failed = append(page.Items, more.Items...), more.Next, append(page.Failed, more.Failed...)
	}
	if n >= len(page.Items) {
		return Placed[model.SessionKey]{}, page.Failed, readview.NotFound(latestName(n))
	}
	at := page.Items[n]
	return Placed[model.SessionKey]{Machine: at.Machine, Value: at.Value.Session.Key}, page.Failed, nil
}

func latestName(n int) string {
	if n == 0 {
		return "session latest"
	}
	return fmt.Sprintf("session latest~%d", n)
}

func ReadEverywhere(ctx context.Context, w io.Writer, machines []Machine, keys []Placed[model.SessionKey], o readview.Options) error {
	if len(machines) == 0 {
		return errors.New("service: no machine to read from")
	}
	by := map[string]store.Reader{}
	for _, m := range machines {
		by[m.Name] = m.Reader
	}
	routes := map[model.SessionKey]store.Reader{}
	plain := make([]model.SessionKey, 0, len(keys))
	for _, k := range keys {
		r, ok := by[k.Machine]
		if !ok {
			return fmt.Errorf("service: no machine named %q", k.Machine)
		}
		if other, seen := routes[k.Value]; seen && other != r {
			return fmt.Errorf("service: %s/%s is on more than one machine; read them one at a time", k.Value.Agent, k.Value.NativeID)
		}
		routes[k.Value] = r
		plain = append(plain, k.Value)
	}
	return readview.Write(ctx, w, routed{Reader: machines[0].Reader, routes: routes}, plain, o)
}

type routed struct {
	store.Reader
	routes map[model.SessionKey]store.Reader
}

func (r routed) at(key model.SessionKey) store.Reader {
	if to, ok := r.routes[key]; ok {
		return to
	}
	return r.Reader
}

func (r routed) GetSession(ctx context.Context, key model.SessionKey) (store.SessionDetail, error) {
	return r.at(key).GetSession(ctx, key)
}

func (r routed) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	return r.at(q.Session).ListItems(ctx, q)
}

func (r routed) GetAttachment(ctx context.Context, key store.AttachmentKey) (model.Attachment, error) {
	return r.at(key.Session).GetAttachment(ctx, key)
}

func MachineLabel(name string) string {
	if name == "" {
		return "local"
	}
	return name
}
