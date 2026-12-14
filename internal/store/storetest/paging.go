package storetest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/store"
)

func runPaging(t *testing.T, open func(t *testing.T) store.Store) {
	ctx := context.Background()
	key := func(id string) model.SessionKey { return model.SessionKey{Agent: srcA.Agent, NativeID: id} }
	session := func(id string, at int64) model.Batch {
		return model.Batch{
			Sessions: []model.Session{{Key: key(id), LastActiveAt: ptr(ts(at))}},
			Items:    []model.Item{{Session: key(id), TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: ptr("needle " + id)}},
		}
	}
	item := func(k model.SessionKey, turn, seq int, text string) model.Item {
		return model.Item{Session: k, TurnSeq: turn, Seq: seq, Kind: model.ItemUserMessage, Text: ptr(text), Bytes: int64(len(text))}
	}

	t.Run("paging: sessions written before the cursor are neither repeated nor shifted in", func(t *testing.T) {
		st := open(t)
		for i, id := range []string{"s1", "s2", "s3"} {
			mustApply(t, st, stA, session(id, int64(30-i*10)))
		}
		first, err := st.ListSessions(ctx, store.SessionQuery{Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		mustApply(t, st, stA, session("newest", 99))
		rest, err := st.ListSessions(ctx, store.SessionQuery{Limit: 2, Cursor: first.Next})
		if err != nil {
			t.Fatal(err)
		}
		equal(t, append(sessionIDs(first.Sessions), sessionIDs(rest.Sessions)...), []string{"s1", "s2", "s3"})
		equal(t, rest.Next, "")
	})

	t.Run("paging: search hits written before the cursor are neither repeated nor shifted in", func(t *testing.T) {
		st := open(t)
		for i, id := range []string{"s1", "s2", "s3"} {
			mustApply(t, st, stA, session(id, int64(30-i*10)))
		}
		q := store.SearchQuery{Text: "needle", Limit: 2}
		first, err := st.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		mustApply(t, st, stA, session("newest", 99))
		q.Cursor = first.Next
		rest, err := st.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, h := range append(first.Hits, rest.Hits...) {
			got = append(got, h.Session.Key.NativeID)
		}
		equal(t, got, []string{"s1", "s2", "s3"})
	})

	t.Run("paging: items cover the session once, with tool calls in their span", func(t *testing.T) {
		st := open(t)
		k := key("s1")
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: k}},
			Items:    []model.Item{item(k, 0, 1, "a"), item(k, 0, 2, "b"), item(k, 1, 0, "c")},
			ToolCalls: []model.ToolCall{
				{Session: k, TurnSeq: 0, ItemSeq: 2, Name: "with item"},
				{Session: k, TurnSeq: 1, ItemSeq: 5, Name: "after the last item"},
			},
		})
		q := store.ItemQuery{Session: k, Limit: 1}
		var items, tools []string
		for i := 0; ; i++ {
			page, err := st.ListItems(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				mustApply(t, st, stA, model.Batch{Items: []model.Item{item(k, 0, 0, "late")}})
			}
			for _, v := range page.Items {
				items = append(items, *v.Text)
			}
			for _, v := range page.ToolCalls {
				tools = append(tools, v.Name)
			}
			if page.Next == "" {
				break
			}
			if i > 5 {
				t.Fatal("paging does not terminate")
			}
			q.Cursor = page.Next
		}
		equal(t, items, []string{"a", "b", "c"})
		equal(t, tools, []string{"with item", "after the last item"})
	})

	t.Run("paging: items start at FromTurn", func(t *testing.T) {
		st := open(t)
		k := key("s1")
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: k}},
			Items:    []model.Item{item(k, 0, 0, "a"), item(k, 2, 0, "b"), item(k, 3, 1, "c")},
		})
		page, err := st.ListItems(ctx, store.ItemQuery{Session: k, FromTurn: 1})
		if err != nil {
			t.Fatal(err)
		}
		equal(t, len(page.Items), 2)
		equal(t, *page.Items[0].Text, "b")
		page, err = st.ListItems(ctx, store.ItemQuery{Session: key("missing")})
		if err != nil || len(page.Items) != 0 || page.Next != "" {
			t.Fatalf("missing session: %+v %v", page, err)
		}
	})

	t.Run("paging: backward items cover the range once, newest page first, ascending within a page", func(t *testing.T) {
		st := open(t)
		k := key("s1")
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: k}},
			Items:    []model.Item{item(k, 0, 1, "a"), item(k, 0, 2, "b"), item(k, 1, 0, "c"), item(k, 2, 0, "d"), item(k, 3, 0, "e")},
			ToolCalls: []model.ToolCall{
				{Session: k, TurnSeq: 0, ItemSeq: 0, Name: "before the first item"},
				{Session: k, TurnSeq: 0, ItemSeq: 2, Name: "with item"},
				{Session: k, TurnSeq: 1, ItemSeq: 5, Name: "after an item"},
				{Session: k, TurnSeq: 3, ItemSeq: 0, Name: "outside the range"},
			},
		})
		before := 3
		q := store.ItemQuery{Session: k, BeforeTurn: &before, Backward: true, Limit: 2}
		var pages [][]string
		var tools []string
		for i := 0; ; i++ {
			page, err := st.ListItems(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				mustApply(t, st, stA, model.Batch{Items: []model.Item{item(k, 2, 1, "late")}})
			}
			var texts []string
			for _, v := range page.Items {
				texts = append(texts, *v.Text)
			}
			pages = append(pages, texts)
			for _, v := range page.ToolCalls {
				tools = append(tools, v.Name)
			}
			if page.Next == "" {
				break
			}
			if i > 5 {
				t.Fatal("paging does not terminate")
			}
			q.Cursor = page.Next
		}
		equal(t, pages, [][]string{{"c", "d"}, {"a", "b"}})
		slices.Sort(tools)
		equal(t, tools, []string{"after an item", "before the first item", "with item"})
	})

	t.Run("paging: items stop before BeforeTurn in both directions", func(t *testing.T) {
		st := open(t)
		k := key("s1")
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: k}},
			Items:    []model.Item{item(k, 0, 0, "a"), item(k, 1, 0, "b"), item(k, 1, 1, "c"), item(k, 2, 0, "d")},
		})
		before := 2
		for _, backward := range []bool{false, true} {
			page, err := st.ListItems(ctx, store.ItemQuery{Session: k, FromTurn: 1, BeforeTurn: &before, Backward: backward})
			if err != nil {
				t.Fatal(err)
			}
			var texts []string
			for _, v := range page.Items {
				texts = append(texts, *v.Text)
			}
			equal(t, texts, []string{"b", "c"})
		}
	})

	t.Run("paging: backward item pages stop at MaxItemPageBytes but always progress", func(t *testing.T) {
		st := open(t)
		k := key("s1")
		half := strings.Repeat("x", store.MaxItemPageBytes/2)
		big := strings.Repeat("y", store.MaxItemPageBytes+1)
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: k}},
			Items:    []model.Item{item(k, 0, 0, big), item(k, 0, 1, "z"), item(k, 0, 2, half), item(k, 0, 3, half)},
		})
		var sizes []int
		q := store.ItemQuery{Session: k, Backward: true}
		for {
			page, err := st.ListItems(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			sizes = append(sizes, len(page.Items))
			if page.Next == "" {
				break
			}
			q.Cursor = page.Next
		}
		equal(t, sizes, []int{2, 1, 1})
	})

	t.Run("paging: item pages stop at MaxItemPageBytes but always progress", func(t *testing.T) {
		st := open(t)
		k := key("s1")
		half := strings.Repeat("x", store.MaxItemPageBytes/2)
		big := strings.Repeat("y", store.MaxItemPageBytes+1)
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: k}},
			Items:    []model.Item{item(k, 0, 0, half), item(k, 0, 1, half), item(k, 0, 2, "z"), item(k, 0, 3, big)},
		})
		var sizes []int
		q := store.ItemQuery{Session: k}
		for {
			page, err := st.ListItems(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			sizes = append(sizes, len(page.Items))
			if page.Next == "" {
				break
			}
			q.Cursor = page.Next
		}
		equal(t, sizes, []int{2, 1, 1})
	})

	t.Run("paging: limits default and cap", func(t *testing.T) {
		st := open(t)
		k := key("s0000")
		b := model.Batch{}
		n := store.MaxPageSize + 1
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("s%04d", i)
			b.Sessions = append(b.Sessions, model.Session{Key: key(id), LastActiveAt: ptr(ts(int64(i)))})
			b.Items = append(b.Items, item(k, 0, i, "needle"))
		}
		mustApply(t, st, stA, b)
		for _, c := range []struct{ limit, want int }{{0, store.DefaultPageSize}, {n + 5, store.MaxPageSize}} {
			s, err := st.ListSessions(ctx, store.SessionQuery{Limit: c.limit})
			if err != nil {
				t.Fatal(err)
			}
			i, err := st.ListItems(ctx, store.ItemQuery{Session: k, Limit: c.limit})
			if err != nil {
				t.Fatal(err)
			}
			h, err := st.Search(ctx, store.SearchQuery{Text: "needle", Limit: c.limit})
			if err != nil {
				t.Fatal(err)
			}
			equal(t, []int{len(s.Sessions), len(i.Items), len(h.Hits)}, []int{c.want, c.want, c.want})
			if s.Next == "" || i.Next == "" || h.Next == "" {
				t.Fatalf("limit %d: a capped page has no Next", c.limit)
			}
		}
	})

	t.Run("paging: a cursor is valid only for the query that issued it", func(t *testing.T) {
		st := open(t)
		for i, id := range []string{"s1", "s2"} {
			mustApply(t, st, stA, session(id, int64(10+i)))
		}
		s, _ := st.ListSessions(ctx, store.SessionQuery{Limit: 1})
		h, _ := st.Search(ctx, store.SearchQuery{Text: "needle", Limit: 1})
		mustApply(t, st, stA, model.Batch{Items: []model.Item{item(key("s1"), 0, 1, "more")}})
		i, _ := st.ListItems(ctx, store.ItemQuery{Session: key("s1"), Limit: 1})
		if s.Next == "" || h.Next == "" || i.Next == "" {
			t.Fatal("expected a second page")
		}
		other := store.SessionFilter{Agents: []model.Agent{srcA.Agent}}
		for name, err := range map[string]error{
			"sessions, other filter":  second(st.ListSessions(ctx, store.SessionQuery{Filter: other, Cursor: s.Next})),
			"sessions, search cursor": second(st.ListSessions(ctx, store.SessionQuery{Cursor: h.Next})),
			"search, other text":      second(st.Search(ctx, store.SearchQuery{Text: "more", Cursor: h.Next})),
			"search, other sort":      second(st.Search(ctx, store.SearchQuery{Text: "needle", Sort: store.SortRelevance, Cursor: h.Next})),
			"items, other session":    second(st.ListItems(ctx, store.ItemQuery{Session: key("s2"), Cursor: i.Next})),
			"items, other start":      second(st.ListItems(ctx, store.ItemQuery{Session: key("s1"), FromTurn: 1, Cursor: i.Next})),
			"items, other direction":  second(st.ListItems(ctx, store.ItemQuery{Session: key("s1"), Backward: true, Cursor: i.Next})),
			"malformed":               second(st.ListItems(ctx, store.ItemQuery{Session: key("s1"), Cursor: "not-a-cursor"})),
		} {
			if !errors.Is(err, store.ErrInvalidCursor) {
				t.Errorf("%s: err = %v, want ErrInvalidCursor", name, err)
			}
		}
		if _, err := st.ListSessions(ctx, store.SessionQuery{Limit: 7, Cursor: s.Next}); err != nil {
			t.Fatalf("changing only Limit: %v", err)
		}
	})
}

func second[T any](_ T, err error) error { return err }

func sessionIDs(list []store.SessionSummary) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.Session.Key.NativeID)
	}
	return out
}
