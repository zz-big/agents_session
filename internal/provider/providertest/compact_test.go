package providertest_test

import (
	"context"
	"reflect"
	"testing"

	"asx/internal/memstore"
	"asx/internal/model"
	"asx/internal/provider/linefile"
	"asx/internal/store"
	"asx/internal/store/storetest"
)

func duplicated() model.Batch {
	key := model.SessionKey{Agent: "fake", NativeID: "s"}
	cwd, branch, first, second, title := "/work", "main", "first", "second", "Title"
	ok := true
	seq := 1
	return model.Batch{
		Sessions: []model.Session{{Key: key, Cwd: &cwd, Branch: &branch}, {Key: key, Cwd: &cwd}},
		Turns:    []model.Turn{{Session: key, End: model.TurnOpen}, {Session: key, End: model.TurnCompleted}},
		Items: []model.Item{
			{Session: key, Kind: model.ItemAssistantMessage, Text: &first, Bytes: 5},
			{Session: key, Seq: 1, Kind: model.ItemToolResult, Text: &first, Bytes: 5},
			{Session: key, Kind: model.ItemAssistantMessage, Text: &second, Bytes: 6},
		},
		ToolCalls:   []model.ToolCall{{Session: key, Name: "run"}, {Session: key, Name: "run", ResultItemSeq: &seq, OK: &ok}},
		Usage:       []model.Usage{{Session: key, Key: "r1"}, {Session: key, Key: "r1", OutputTokens: new(int64)}},
		Titles:      []model.SessionTitle{{Session: key, Title: "Old"}, {Session: key, Title: title}},
		Attachments: []model.Attachment{{Session: key, Kind: model.AttachmentImage, MediaType: "image/png"}, {Session: key, Kind: model.AttachmentImage, MediaType: "image/jpeg"}},
		Diagnostics: []model.Diagnostic{{Key: "1", Message: "first"}, {Key: "1", Message: "second"}},
	}
}

func applied(t *testing.T, b model.Batch) storetest.Snapshot {
	t.Helper()
	st := memstore.New()
	ref := model.SourceRef{Agent: "fake", Path: "/Users/me/.fake/s.log"}
	for i := range b.Diagnostics {
		b.Diagnostics[i].Source = ref
	}
	if err := st.Apply(context.Background(), store.SourceState{Ref: ref, Cursor: model.Cursor("c"), ParserVersion: 1}, b); err != nil {
		t.Fatal(err)
	}
	return storetest.Dump(t, st)
}

func TestCompactStoresTheSameResultAsTheRawBatch(t *testing.T) {
	raw := duplicated()
	compacted := duplicated()
	linefile.Compact(&compacted)
	if !reflect.DeepEqual(applied(t, compacted), applied(t, raw)) {
		t.Fatal("compacted batch stores a different result")
	}
	if len(compacted.Sessions) != 1 || len(compacted.Turns) != 1 || len(compacted.Items) != 2 || len(compacted.ToolCalls) != 1 ||
		len(compacted.Usage) != 1 || len(compacted.Titles) != 1 || len(compacted.Attachments) != 1 {
		t.Fatalf("duplicates kept: %+v", compacted)
	}
	if len(compacted.Diagnostics) != 2 {
		t.Fatalf("diagnostics changed: %+v", compacted.Diagnostics)
	}
}
