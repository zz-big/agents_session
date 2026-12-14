package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"asx/internal/export"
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

func (e MachineError) Error() string { return fmt.Sprintf("%s: %v", MachineLabel(e.Machine), e.Err) }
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
	asked := 0
	for i, p := range pages {
		if errors.Is(p.err, errDone) {
			continue
		}
		asked++
		if p.err != nil {
			out.Failed = append(out.Failed, MachineError{Machine: machines[i].Name, Err: p.err})
		}
	}
	if err := failedEverywhere(asked, out.Failed); err != nil {
		return MergedPage[T]{}, err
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

func failedEverywhere(asked int, failed []MachineError) error {
	if asked == 0 || len(failed) < asked {
		return nil
	}
	if len(failed) == 1 {
		return failed[0].Err
	}
	errs := make([]error, len(failed))
	for i, f := range failed {
		errs[i] = f
	}
	return errors.Join(errs...)
}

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
	if err := failedEverywhere(len(machines), failed); err != nil {
		return "", failed, err
	}
	return "", failed, readview.NotFound("session " + string(key.Agent) + "/" + key.NativeID)
}

func newestEverywhere(ctx context.Context, machines []Machine, filter store.SessionFilter, count int) ([]Placed[model.SessionKey], []MachineError, error) {
	page, err := ListEverywhere(ctx, machines, store.SessionQuery{Filter: filter, Limit: count})
	if err != nil {
		return nil, nil, err
	}
	for len(page.Items) < count && page.Next != "" {
		more, err := ListEverywhere(ctx, machines, store.SessionQuery{Filter: filter, Limit: count - len(page.Items), Cursor: page.Next})
		if err != nil {
			return nil, nil, err
		}
		page.Items, page.Next, page.Failed = append(page.Items, more.Items...), more.Next, append(page.Failed, more.Failed...)
	}
	out := make([]Placed[model.SessionKey], len(page.Items))
	for i, at := range page.Items {
		out[i] = Placed[model.SessionKey]{Machine: at.Machine, Value: at.Value.Session.Key}
	}
	return out, page.Failed, nil
}

func latestName(n int) string {
	if n == 0 {
		return "session latest"
	}
	return fmt.Sprintf("session latest~%d", n)
}

func ReadEverywhere(ctx context.Context, w io.Writer, machines []Machine, keys []Placed[model.SessionKey], o readview.Options) error {
	routes, plain, err := route(machines, keys)
	if err != nil {
		return err
	}
	return readview.Write(ctx, w, routes, plain, o)
}

func ExportEverywhere(ctx context.Context, w io.Writer, machines []Machine, key Placed[model.SessionKey], f export.Format) error {
	routes, _, err := route(machines, []Placed[model.SessionKey]{key})
	if err != nil {
		return err
	}
	return export.Write(ctx, w, routes, key.Value, f)
}

func route(machines []Machine, keys []Placed[model.SessionKey]) (routed, []model.SessionKey, error) {
	by := map[string]store.Reader{}
	for _, m := range machines {
		by[m.Name] = m.Reader
	}
	routes := routed{}
	plain := make([]model.SessionKey, 0, len(keys))
	for _, k := range keys {
		r, ok := by[k.Machine]
		if !ok {
			return nil, nil, fmt.Errorf("service: no machine named %q", k.Machine)
		}
		if other, seen := routes[k.Value]; seen && other != r {
			return nil, nil, fmt.Errorf("service: %s/%s is on more than one machine; read them one at a time", k.Value.Agent, k.Value.NativeID)
		}
		routes[k.Value] = r
		plain = append(plain, k.Value)
	}
	return routes, plain, nil
}

type routed map[model.SessionKey]store.Reader

func (r routed) at(key model.SessionKey) (store.Reader, error) {
	to, ok := r[key]
	if !ok {
		return nil, fmt.Errorf("service: no machine holds %s/%s", key.Agent, key.NativeID)
	}
	return to, nil
}

func (r routed) GetSession(ctx context.Context, key model.SessionKey) (store.SessionDetail, error) {
	to, err := r.at(key)
	if err != nil {
		return store.SessionDetail{}, err
	}
	return to.GetSession(ctx, key)
}

func (r routed) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	to, err := r.at(q.Session)
	if err != nil {
		return store.ItemPage{}, err
	}
	return to.ListItems(ctx, q)
}

func MachineLabel(name string) string {
	if name == "" {
		return "local"
	}
	return name
}
