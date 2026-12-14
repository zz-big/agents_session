package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"asx/internal/model"
	"asx/internal/store"
)

func TestSearchSnippetsFromLargeTexts(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "search.db"), ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	k := model.SessionKey{Agent: "codex", NativeID: "large-texts"}
	first := "needle first " + strings.Repeat("x", 1<<20)
	second := strings.Repeat("y", 1<<20) + " needle last"
	b := model.Batch{Sessions: []model.Session{{Key: k, Cwd: new("/w")}}, Titles: []model.SessionTitle{{Session: k, Title: "Needle title"}}, Items: []model.Item{
		{Session: k, Seq: 0, Kind: model.ItemUserMessage, Text: &first},
		{Session: k, Seq: 1, Kind: model.ItemAssistantMessage, Text: &second},
	}}
	if err = s.Apply(ctx, store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/fixture"}}, b); err != nil {
		t.Fatal(err)
	}
	page, err := s.Search(ctx, store.SearchQuery{Text: "needle"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Hits) != 3 || page.Hits[0].Field != store.FieldTitle || page.Hits[1].ItemSeq == nil || *page.Hits[1].ItemSeq != 0 || page.Hits[2].ItemSeq == nil || *page.Hits[2].ItemSeq != 1 {
		t.Fatalf("snippet ordering: %+v", page.Hits)
	}
	for _, h := range page.Hits {
		if !strings.Contains(strings.ToLower(h.Snippet), "needle") || utf8.RuneCountInString(h.Snippet) > store.SnippetRunes+6 {
			t.Fatalf("invalid bounded snippet: %q", h.Snippet)
		}
	}
}
