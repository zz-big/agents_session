package service

import (
	"context"
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/store"
)

type Ref struct {
	Key    model.SessionKey
	Latest bool
	Back   int
}

func Place(ctx context.Context, r store.Reader, refs []Ref, filter store.SessionFilter) ([]model.SessionKey, error) {
	newest, err := newestSessions(ctx, r, refs, filter)
	if err != nil {
		return nil, err
	}
	out := make([]model.SessionKey, len(refs))
	for i, ref := range refs {
		if ref.Latest {
			if ref.Back >= len(newest) {
				return nil, readview.NotFound(latestName(ref.Back))
			}
			out[i] = newest[ref.Back]
			continue
		}
		if _, err := r.GetSession(ctx, ref.Key); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, readview.NotFound("session " + string(ref.Key.Agent) + "/" + ref.Key.NativeID)
			}
			return nil, err
		}
		out[i] = ref.Key
	}
	return out, nil
}

func newestSessions(ctx context.Context, r store.Reader, refs []Ref, filter store.SessionFilter) ([]model.SessionKey, error) {
	count := 0
	for _, ref := range refs {
		if ref.Latest {
			count = max(count, ref.Back+1)
		}
	}
	var keys []model.SessionKey
	q := store.SessionQuery{Filter: filter, Limit: count}
	for len(keys) < count {
		page, err := r.ListSessions(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, s := range page.Sessions {
			keys = append(keys, s.Session.Key)
		}
		if page.Next == "" {
			break
		}
		q.Cursor, q.Limit = page.Next, count-len(keys)
	}
	return keys, nil
}

func latestName(n int) string {
	if n == 0 {
		return "session latest"
	}
	return fmt.Sprintf("session latest~%d", n)
}
