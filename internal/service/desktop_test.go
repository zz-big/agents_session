package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"asx/internal/memstore"
	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/store"
)

func desktopFixture(t *testing.T) *Desktop {
	t.Helper()
	st := memstore.New()
	key := model.SessionKey{Agent: "codex", NativeID: "session-a"}
	cwd, title, text, args := "/work/example", "Example", "find the prompt", "ls"
	result, ok := 1, true
	started, active := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	model5 := "model-a"
	batch := model.Batch{
		Sessions: []model.Session{{Key: key, Cwd: &cwd, StartedAt: &started, LastActiveAt: &active}},
		Titles:   []model.SessionTitle{{Session: key, Title: title}},
		Turns:    []model.Turn{{Session: key, Seq: 0, End: model.TurnCompleted, Model: &model5}},
		Items: []model.Item{
			{Session: key, TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: &text, Bytes: int64(len(text))},
			{Session: key, TurnSeq: 0, Seq: 1, Kind: model.ItemToolResult, Text: nil},
			{Session: key, TurnSeq: 0, Seq: 2, Kind: model.ItemToolCall, Text: &args, Bytes: 2},
		},
		ToolCalls: []model.ToolCall{{Session: key, TurnSeq: 0, ItemSeq: 2, Name: "shell", ArgSummary: &args, ResultItemSeq: &result, OK: &ok}},
	}
	ref := model.SourceRef{Agent: "codex", Path: "/fake/session-a.jsonl"}
	if err := st.Apply(context.Background(), store.SourceState{Ref: ref}, batch); err != nil {
		t.Fatal(err)
	}
	scope, err := projects.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scope.Select(context.Background(), []string{"/work"}); err != nil {
		t.Fatal(err)
	}
	return NewDesktop(st, scope, nil)
}

func wire(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDesktopWireNames(t *testing.T) {
	d := desktopFixture(t)
	ctx := context.Background()
	key := SessionKey{Agent: "codex", NativeID: "session-a"}

	summary, err := d.Session(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := wire(t, summary), `{"session":{"agent":"codex","nativeId":"session-a"},"title":"Example","cwd":"/work/example","project":"/work","branch":null,"startedAt":"2026-01-01T00:00:00Z","lastActiveAt":"2026-01-01T00:05:00Z","turns":1,"agentVersion":null,"models":["model-a"],"inputTokens":0,"outputTokens":0,"cacheRead":0}`; got != want {
		t.Fatalf("summary:\n%s\nwant:\n%s", got, want)
	}

	items, err := d.Items(ctx, ItemRequest{Session: key})
	if err != nil {
		t.Fatal(err)
	}
	got := wire(t, items)
	for _, want := range []string{
		`{"session":{"agent":"codex","nativeId":"session-a"},"turnSeq":0,"seq":1,"kind":"tool_result","text":null}`,
		`"toolCalls":[{"session":{"agent":"codex","nativeId":"session-a"},"turnSeq":0,"itemSeq":2,"name":"shell","argSummary":"ls","resultItemSeq":1,"ok":true}]`,
		`"next":""`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("items:\n%s\nmissing:\n%s", got, want)
		}
	}
	for _, internal := range []string{`"Session"`, `"NativeID"`, `"Bytes"`, `"At"`, `"Duration"`} {
		if strings.Contains(got, internal) {
			t.Fatalf("items leak %s:\n%s", internal, got)
		}
	}

	hits, err := d.Search(ctx, SearchRequest{Text: "prompt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Hits) != 1 || !strings.Contains(wire(t, hits), `"title":"Example","project":"/work","at":"2026-01-01T00:05:00Z","field":"user_input","turnSeq":0,"itemSeq":0`) {
		t.Fatalf("search: %s", wire(t, hits))
	}
}

func TestDesktopEmptyPagesAreArrays(t *testing.T) {
	d := desktopFixture(t)
	ctx := context.Background()
	items, err := d.Items(ctx, ItemRequest{Session: SessionKey{Agent: "codex", NativeID: "session-a"}, Kinds: []model.ItemKind{model.ItemReasoning}})
	if err != nil {
		t.Fatal(err)
	}
	if got := wire(t, items); got != `{"items":[],"toolCalls":[],"next":""}` {
		t.Fatalf("items: %s", got)
	}
	hits, err := d.Search(ctx, SearchRequest{Text: "absent"})
	if err != nil {
		t.Fatal(err)
	}
	if got := wire(t, hits); got != `{"hits":[],"next":""}` {
		t.Fatalf("search: %s", got)
	}
}

func TestDesktopSessionsPageOneSelectedProject(t *testing.T) {
	d := desktopFixture(t)
	ctx := context.Background()
	page, err := d.Sessions(ctx, SessionsRequest{Project: "/work"})
	if err != nil || len(page.Sessions) != 1 || page.Sessions[0].Project != "/work" || page.Sessions[0].Turns != 1 {
		t.Fatalf("project page: %+v %v", page, err)
	}
	if _, err := d.Sessions(ctx, SessionsRequest{Project: "/work/example"}); err == nil {
		t.Fatal("unselected project listed")
	}
}
