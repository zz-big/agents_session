package storetest

import (
	"context"
	"sort"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/store"
)

const (
	cnTest      = "\u6d4b\u8bd5"
	cnInterface = "\u63a5\u53e3"
	cnReversed  = "\u53e3\u63a5"
	cnPhrase    = cnTest + cnInterface
	cnSecond    = "\u8bd5"
)

func runSearch(t *testing.T, open func(t *testing.T) store.Store) {
	ctx := context.Background()
	a := model.SessionKey{Agent: "a", NativeID: "s1"}
	b := model.SessionKey{Agent: "b", NativeID: "s2"}
	seed := func(t *testing.T) store.Store {
		st := open(t)
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: a, Cwd: ptr("/w"), RepoID: ptr("example.com/team/one"), LastActiveAt: ptr(ts(30))}},
			Turns:    []model.Turn{{Session: a, Seq: 0, End: model.TurnCompleted}},
			Items: []model.Item{
				{Session: a, TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: ptr("Please fix the " + cnPhrase + " bug")},
				{Session: a, TurnSeq: 0, Seq: 1, Kind: model.ItemAssistantMessage, Text: ptr("Done with Capture")},
				{Session: a, TurnSeq: 0, Seq: 2, Kind: model.ItemReasoning, Text: ptr("think about capture")},
				{Session: a, TurnSeq: 0, Seq: 3, Kind: model.ItemToolResult, Text: ptr("capture log")},
				{Session: a, TurnSeq: 0, Seq: 4, Kind: model.ItemReasoning, Bytes: 9},
				{Session: a, TurnSeq: 0, Seq: 5, Kind: model.ItemCompaction, Text: ptr("capture compacted")},
			},
			Titles: []model.SessionTitle{{Session: a, Title: "Capture engine design"}},
		})
		mustApply(t, st, stB, model.Batch{
			Sessions: []model.Session{{Key: b, ParentID: ptr("s1"), RepoID: ptr("example.com/team/two"), LastActiveAt: ptr(ts(20))}},
			Turns:    []model.Turn{{Session: b, Seq: 0, End: model.TurnCompleted}},
			Items: []model.Item{
				{Session: b, TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: ptr("unrelated words")},
				{Session: b, TurnSeq: 0, Seq: 1, Kind: model.ItemAssistantMessage, Text: ptr("the " + cnInterface + " changed")},
			},
		})
		return st
	}
	search := func(t *testing.T, st store.Store, q store.SearchQuery) store.SearchPage {
		t.Helper()
		page, err := st.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	hitIDs := func(hits []store.SearchHit) []string {
		var out []string
		for _, h := range hits {
			pos := "-"
			if h.TurnSeq != nil {
				pos = itoa(*h.TurnSeq) + "." + itoa(*h.ItemSeq)
			}
			out = append(out, string(h.Session.Key.Agent)+"/"+string(h.Field)+"/"+pos)
		}
		return out
	}

	t.Run("search: default fields are user input, title and assistant", func(t *testing.T) {
		st := seed(t)
		page := search(t, st, store.SearchQuery{Text: "capture"})
		equal(t, hitIDs(page.Hits), []string{"a/title/-", "a/assistant/0.1"})
		equal(t, page.Next, "")
	})

	t.Run("search: explicit fields reach reasoning and tools only", func(t *testing.T) {
		st := seed(t)
		page := search(t, st, store.SearchQuery{Text: "capture", Fields: []store.SearchField{store.FieldTool, store.FieldReasoning}})
		equal(t, hitIDs(page.Hits), []string{"a/reasoning/0.2", "a/tool/0.3"})
	})

	t.Run("search: two-character Chinese words and phrases", func(t *testing.T) {
		st := seed(t)
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: cnInterface}).Hits), []string{"a/user_input/0.0", "b/assistant/0.1"})
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: cnPhrase}).Hits), []string{"a/user_input/0.0"})
		equal(t, len(search(t, st, store.SearchQuery{Text: cnReversed}).Hits), 0)
	})

	t.Run("search: all groups must match", func(t *testing.T) {
		st := seed(t)
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: "fix " + cnTest}).Hits), []string{"a/user_input/0.0"})
		equal(t, len(search(t, st, store.SearchQuery{Text: "fix missing"}).Hits), 0)
	})

	t.Run("search: filters apply to hits", func(t *testing.T) {
		st := seed(t)
		q := store.SearchQuery{Text: cnInterface}
		q.Filter.Agents = []model.Agent{"b"}
		equal(t, hitIDs(search(t, st, q).Hits), []string{"b/assistant/0.1"})
		q.Filter = store.SessionFilter{Subagent: ptr(false)}
		equal(t, hitIDs(search(t, st, q).Hits), []string{"a/user_input/0.0"})
		q.Filter = store.SessionFilter{RepoID: ptr("example.com/team/two")}
		equal(t, hitIDs(search(t, st, q).Hits), []string{"b/assistant/0.1"})
		q.Filter = store.SessionFilter{Since: ptr(ts(25))}
		equal(t, hitIDs(search(t, st, q).Hits), []string{"a/user_input/0.0"})
	})

	t.Run("search: paging with a cursor covers every hit once", func(t *testing.T) {
		st := seed(t)
		all := hitIDs(search(t, st, store.SearchQuery{Text: cnInterface}).Hits)
		var paged []string
		cursor := ""
		for i := 0; ; i++ {
			page := search(t, st, store.SearchQuery{Text: cnInterface, Limit: 1, Cursor: cursor})
			equal(t, len(page.Hits), 1)
			paged = append(paged, hitIDs(page.Hits)...)
			if page.Next == "" {
				break
			}
			if i > len(all) {
				t.Fatal("paging does not terminate")
			}
			cursor = page.Next
		}
		equal(t, paged, all)
	})

	t.Run("search: relevance returns the same hits", func(t *testing.T) {
		st := seed(t)
		byTime := hitIDs(search(t, st, store.SearchQuery{Text: "capture", Fields: []store.SearchField{store.FieldTitle, store.FieldAssistant, store.FieldTool}}).Hits)
		byRel := hitIDs(search(t, st, store.SearchQuery{Text: "capture", Fields: []store.SearchField{store.FieldTitle, store.FieldAssistant, store.FieldTool}, Sort: store.SortRelevance}).Hits)
		sort.Strings(byTime)
		sort.Strings(byRel)
		equal(t, byRel, byTime)
	})

	t.Run("search: hits carry their session record and title", func(t *testing.T) {
		st := seed(t)
		hits := search(t, st, store.SearchQuery{Text: cnInterface}).Hits
		equal(t, len(hits), 2)
		equal(t, *hits[0].Session.RepoID, "example.com/team/one")
		equal(t, *hits[0].Session.LastActiveAt, ts(30))
		equal(t, *hits[0].Title, "Capture engine design")
		equal(t, *hits[1].Session.ParentID, "s1")
		equal(t, hits[1].Title == nil, true)
	})

	t.Run("search: snippets come from the original text", func(t *testing.T) {
		st := seed(t)
		page := search(t, st, store.SearchQuery{Text: "capture"})
		equal(t, strings.Contains(page.Hits[0].Snippet, "Capture engine"), true)
		equal(t, strings.Contains(page.Hits[1].Snippet, "Done with Capture"), true)
	})

	t.Run("search: tool results match on their first ToolResultIndexBytes only", func(t *testing.T) {
		st := open(t)
		pad := strings.Repeat("x ", store.ToolResultIndexBytes/2)
		long := "early " + pad + " late"
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{{Key: a, Cwd: ptr("/w")}},
			Items: []model.Item{
				{Session: a, TurnSeq: 0, Seq: 0, Kind: model.ItemToolResult, Text: &long},
				{Session: a, TurnSeq: 0, Seq: 1, Kind: model.ItemAssistantMessage, Text: &long},
			},
		})
		tool := []store.SearchField{store.FieldTool, store.FieldAssistant}
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: "early", Fields: tool}).Hits), []string{"a/tool/0.0", "a/assistant/0.1"})
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: "late", Fields: tool}).Hits), []string{"a/assistant/0.1"})
	})

	t.Run("search: words match as prefixes regardless of case", func(t *testing.T) {
		st := seed(t)
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: "cap"}).Hits), []string{"a/title/-", "a/assistant/0.1"})
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: "CAPTURE engine"}).Hits), []string{"a/title/-"})
	})

	t.Run("search: one Chinese character matches as a prefix", func(t *testing.T) {
		st := seed(t)
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: cnSecond}).Hits), []string{"a/user_input/0.0"})
	})

	t.Run("search: a one-character word matches only exactly", func(t *testing.T) {
		st := seed(t)
		mustApply(t, st, stA, model.Batch{Items: []model.Item{{Session: a, TurnSeq: 0, Seq: 6, Kind: model.ItemUserMessage, Text: ptr("a apple x2")}}})
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: "a"}).Hits), []string{"a/user_input/0.6"})
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: "ap"}).Hits), []string{"a/user_input/0.6"})
		equal(t, len(search(t, st, store.SearchQuery{Text: "x"}).Hits), 0)
		equal(t, len(search(t, st, store.SearchQuery{Text: "f"}).Hits), 0)
	})

	t.Run("search: empty query finds nothing", func(t *testing.T) {
		st := seed(t)
		equal(t, len(search(t, st, store.SearchQuery{Text: " ,. "}).Hits), 0)
	})

	t.Run("search: reset removes hits and a later title is indexed", func(t *testing.T) {
		st := seed(t)
		if err := st.ResetSource(ctx, srcB); err != nil {
			t.Fatal(err)
		}
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: cnInterface}).Hits), []string{"a/user_input/0.0"})
		mustApply(t, st, stA, model.Batch{Titles: []model.SessionTitle{{Session: a, Title: "Renamed planning"}}})
		equal(t, len(search(t, st, store.SearchQuery{Text: "engine"}).Hits), 0)
		equal(t, hitIDs(search(t, st, store.SearchQuery{Text: "planning"}).Hits), []string{"a/title/-"})
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
