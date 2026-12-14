package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/remote"
	"asx/internal/store"
	"asx/internal/testkit"
)

func storeWith(t *testing.T, prefix string, hours ...int) store.Store {
	t.Helper()
	st := testkit.TempStore(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, h := range hours {
		key := model.SessionKey{Agent: "codex", NativeID: fmt.Sprintf("%s-%02d", prefix, h)}
		at := base.Add(time.Duration(h) * time.Hour)
		text := "needle in " + key.NativeID
		batch := model.Batch{
			Sessions: []model.Session{{Key: key, StartedAt: &at, LastActiveAt: &at}},
			Turns:    []model.Turn{{Session: key, Seq: 0, End: model.TurnCompleted}},
			Items:    []model.Item{{Session: key, TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: &text, Bytes: int64(len(text))}},
		}
		if err := st.Apply(context.Background(), store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/fake/" + key.NativeID + ".jsonl"}}, batch); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

type unreachableReader struct{ store.Reader }

func (unreachableReader) ListSessions(context.Context, store.SessionQuery) (store.SessionPage, error) {
	return store.SessionPage{}, remote.Unreachable{Host: "asx-gone", Reason: remote.NoAnswer}
}

func (unreachableReader) GetSession(context.Context, model.SessionKey) (store.SessionDetail, error) {
	return store.SessionDetail{}, remote.Unreachable{Host: "asx-gone", Reason: remote.NoAnswer}
}

func pageAll(t *testing.T, machines []Machine, limit int) ([]string, []MachineError) {
	t.Helper()
	var got []string
	var failed []MachineError
	cursor := ""
	for range 20 {
		page, err := ListEverywhere(context.Background(), machines, store.SessionQuery{Limit: limit, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) == 0 && page.Next != "" {
			t.Fatal("an empty page promised more")
		}
		for _, it := range page.Items {
			got = append(got, MachineLabel(it.Machine)+":"+it.Value.Session.Key.NativeID)
		}
		failed = append(failed, page.Failed...)
		if cursor = page.Next; cursor == "" {
			return got, failed
		}
	}
	t.Fatal("paging never ended")
	return nil, nil
}

func TestListingEverywhereMergesNewestFirstAcrossPagesWithoutLosingOrRepeatingSessions(t *testing.T) {
	machines := []Machine{{"", storeWith(t, "here", 1, 4, 5, 9)}, {"asx-studio", storeWith(t, "there", 2, 3, 6, 7, 8)}}
	want := []string{"asx-studio:there-08", "asx-studio:there-07", "asx-studio:there-06", "local:here-05", "local:here-04", "asx-studio:there-03", "asx-studio:there-02", "local:here-01"}
	want = append([]string{"local:here-09"}, want...)
	for _, limit := range []int{1, 2, 3, 50} {
		got, failed := pageAll(t, machines, limit)
		if !slices.Equal(got, want) || len(failed) != 0 {
			t.Fatalf("limit %d: %v (failed %v), want %v", limit, got, failed, want)
		}
	}
}

func TestAnUnreachableMachineIsReportedOnceAndTheOthersStillList(t *testing.T) {
	here := storeWith(t, "here", 1, 2)
	machines := []Machine{{"", here}, {"asx-gone", unreachableReader{here}}}
	got, failed := pageAll(t, machines, 1)
	if !slices.Equal(got, []string{"local:here-02", "local:here-01"}) {
		t.Fatalf("listed %v", got)
	}
	if len(failed) != 1 || failed[0].Machine != "asx-gone" || !errors.Is(failed[0], remote.ErrUnreachable) {
		t.Fatalf("failed %v", failed)
	}
}

func TestACursorFromAnotherQueryIsRefused(t *testing.T) {
	machines := []Machine{{"", storeWith(t, "here", 1, 2)}}
	page, err := ListEverywhere(context.Background(), machines, store.SessionQuery{Limit: 1})
	if err != nil || page.Next == "" {
		t.Fatalf("%+v %v", page, err)
	}
	agent := model.Agent("codex")
	if _, err := ListEverywhere(context.Background(), machines, store.SessionQuery{Filter: store.SessionFilter{Agents: []model.Agent{agent}}, Cursor: page.Next}); !errors.Is(err, store.ErrInvalidCursor) {
		t.Fatalf("got %v, want ErrInvalidCursor", err)
	}
}

func TestSearchingEverywhereSortsByTimeAndRefusesRelevance(t *testing.T) {
	machines := []Machine{{"", storeWith(t, "here", 1, 3)}, {"asx-studio", storeWith(t, "there", 2)}}
	page, err := SearchEverywhere(context.Background(), machines, store.SearchQuery{Text: "needle", Sort: store.SortTime})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range page.Items {
		got = append(got, h.Value.Session.Key.NativeID)
	}
	if !slices.Equal(got, []string{"here-03", "there-02", "here-01"}) {
		t.Fatalf("hits %v", got)
	}
	if _, err := SearchEverywhere(context.Background(), machines, store.SearchQuery{Text: "needle", Sort: store.SortRelevance}); !errors.Is(err, ErrRelevanceAcrossMachines) {
		t.Fatalf("relevance: %v", err)
	}
}

func TestLocateFindsTheFirstMachineThatHasTheSession(t *testing.T) {
	here, there := storeWith(t, "here", 1), storeWith(t, "there", 2)
	machines := []Machine{{"", here}, {"asx-gone", unreachableReader{here}}, {"asx-studio", there}}
	at, failed, err := Locate(context.Background(), machines, model.SessionKey{Agent: "codex", NativeID: "there-02"})
	if err != nil || at != "asx-studio" || len(failed) != 0 {
		t.Fatalf("at %q failed %v err %v", at, failed, err)
	}
	_, failed, err = Locate(context.Background(), machines, model.SessionKey{Agent: "codex", NativeID: "nowhere"})
	if !errors.Is(err, store.ErrNotFound) || len(failed) != 1 {
		t.Fatalf("missing: failed %v err %v", failed, err)
	}
}

func TestLatestEverywhereCountsBackAcrossMachines(t *testing.T) {
	machines := []Machine{{"", storeWith(t, "here", 1, 4)}, {"asx-studio", storeWith(t, "there", 2, 3)}}
	for n, want := range []string{"here-04", "there-03", "there-02", "here-01"} {
		at, _, err := LatestEverywhere(context.Background(), machines, store.SessionFilter{}, n)
		if err != nil || at.Value.NativeID != want {
			t.Fatalf("latest~%d: %+v %v, want %s", n, at, err, want)
		}
	}
	if _, _, err := LatestEverywhere(context.Background(), machines, store.SessionFilter{}, 4); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("past the end: %v", err)
	}
}

func TestReadingEverywhereReadsEachSessionFromItsMachine(t *testing.T) {
	machines := []Machine{{"", storeWith(t, "here", 1)}, {"asx-studio", storeWith(t, "there", 2)}}
	keys := []Placed[model.SessionKey]{{"asx-studio", model.SessionKey{Agent: "codex", NativeID: "there-02"}}, {"", model.SessionKey{Agent: "codex", NativeID: "here-01"}}}
	var out bytes.Buffer
	if err := ReadEverywhere(context.Background(), &out, machines, keys, readview.Options{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "needle in there-02") || !strings.Contains(out.String(), "needle in here-01") {
		t.Fatalf("read %q", out.String())
	}
}

func TestRoutedReadsRefuseASessionWithoutAMachine(t *testing.T) {
	routes := routed{}
	key := model.SessionKey{Agent: "codex", NativeID: "unplaced"}
	if _, err := routes.GetSession(context.Background(), key); err == nil {
		t.Fatal("read a session that was placed on no machine")
	}
	if _, err := routes.ListItems(context.Background(), store.ItemQuery{Session: key}); err == nil {
		t.Fatal("listed items of a session that was placed on no machine")
	}
}
