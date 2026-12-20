package storetest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/store"
)

func runReadFilters(t *testing.T, open func(*testing.T) store.Store) {
	ctx := context.Background()
	t.Run("read: kinds filter before paging and byte cap", func(t *testing.T) {
		st := open(t)
		k := model.SessionKey{Agent: "example", NativeID: "read"}
		b := model.Batch{Sessions: []model.Session{{Key: k, Cwd: ptr("/w")}}, Turns: []model.Turn{{Session: k, End: model.TurnOpen}}}
		huge := strings.Repeat("x", store.MaxItemPageBytes+1)
		for i, kind := range []model.ItemKind{model.ItemUserMessage, model.ItemToolCall, model.ItemToolResult, model.ItemAssistantMessage, model.ItemAssistantMessage} {
			text := "text"
			if kind == model.ItemToolResult {
				text = huge
			}
			v := model.Item{Session: k, Seq: i, Kind: kind, Text: &text}
			if kind == model.ItemToolCall {
				v.Call = &model.Call{Name: "Read"}
			}
			b.Items = append(b.Items, v)
		}
		mustApply(t, st, store.SourceState{Ref: model.SourceRef{Agent: k.Agent, Path: "/fixture"}}, b)
		q := store.ItemQuery{Session: k, Kinds: []model.ItemKind{model.ItemUserMessage, model.ItemAssistantMessage}, Limit: 1}
		var seqs []int
		cursor := ""
		for {
			p, err := st.ListItems(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range p.Items {
				seqs = append(seqs, item.Seq)
				if item.Kind == model.ItemToolResult {
					t.Fatal("excluded body")
				}
			}
			if p.Next == "" {
				break
			}
			if cursor == "" {
				cursor = p.Next
			}
			q.Cursor = p.Next
		}
		equal(t, seqs, []int{0, 3, 4})
		q.Kinds = []model.ItemKind{model.ItemToolResult}
		q.Cursor = cursor
		if _, err := st.ListItems(ctx, q); !errors.Is(err, store.ErrInvalidCursor) {
			t.Fatalf("cursor %v", err)
		}
		q.Cursor = ""
		p, err := st.ListItems(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Items) != 1 || len(*p.Items[0].Text) != len(huge) {
			t.Fatal("oversized item lost")
		}
		q.Kinds = []model.ItemKind{model.ItemToolCall}
		p, err = st.ListItems(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Items) != 1 || p.Items[0].Call == nil || p.Items[0].Call.Name != "Read" {
			t.Fatal("call join")
		}
		q.Kinds = []model.ItemKind{model.ItemReasoning}
		p, err = st.ListItems(ctx, q)
		if err != nil || len(p.Items) != 0 {
			t.Fatal("empty filtered page", err)
		}
	})
	t.Run("read: cwd boundaries wildcards and case", func(t *testing.T) {
		st := open(t)
		paths := []string{"/a/b", "/a/b/c", "/a/bc", "/A/b/c", "/a/%_/child", "/a/xx/child", "/a/\\/child", `c:\work\project`, `C:\work\project\child`, `C:\work\project-other`, `D:\work\project`, `\\server\share\project\child`, `C:\work\other\..\project\child`, `\\?\C:\work\project\other`, `\\?\UNC\server\share\project\other`, `c:\Work\Project\Deep`, "//a/b/deep"}
		b := model.Batch{}
		for i, path := range paths {
			p := path
			k := model.SessionKey{Agent: "example", NativeID: string(rune('a' + i))}
			b.Sessions = append(b.Sessions, model.Session{Key: k, Cwd: &p})
		}
		b.Sessions = append(b.Sessions, model.Session{Key: model.SessionKey{Agent: "example", NativeID: "unknown"}, ParentID: ptr("p")})
		mustApply(t, st, store.SourceState{Ref: model.SourceRef{Agent: "example", Path: "/fixture"}}, b)
		for _, tc := range []struct {
			path  string
			count int
		}{{"/a/b", 3}, {"/a/b/", 3}, {"/A/b", 1}, {"/a/%_", 1}, {"/a/\\", 1}, {"/", 8}, {`C:\work\project`, 5}, {"c:/work/project/", 5}, {"C:/", 6}, {"D:/work/project", 1}, {`\\server\share\project`, 2}, {"//server/share/project", 0}} {
			p, err := st.ListSessions(ctx, store.SessionQuery{Filter: store.SessionFilter{CwdUnder: &tc.path}})
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Sessions) != tc.count {
				t.Fatalf("%s: %d", tc.path, len(p.Sessions))
			}
		}
	})
}

func runFilteredByteCap(t *testing.T, open func(*testing.T) store.Store) {
	t.Run("read: matching item bytes bound each filtered page", func(t *testing.T) {
		st := open(t)
		key := model.SessionKey{Agent: "example", NativeID: "large-filtered"}
		text := strings.Repeat("x", store.MaxItemPageBytes/2+1)
		mustApply(t, st, store.SourceState{Ref: model.SourceRef{Agent: key.Agent, Path: "/filtered"}}, model.Batch{Sessions: []model.Session{{Key: key, Cwd: ptr("/w")}}, Turns: []model.Turn{{Session: key, End: model.TurnOpen}}, Items: []model.Item{
			{Session: key, Seq: 0, Kind: model.ItemAssistantMessage, Text: &text},
			{Session: key, Seq: 1, Kind: model.ItemToolResult, Text: &text},
			{Session: key, Seq: 2, Kind: model.ItemAssistantMessage, Text: &text},
		}})
		q := store.ItemQuery{Session: key, Kinds: []model.ItemKind{model.ItemAssistantMessage}, Limit: store.MaxPageSize}
		first, err := st.ListItems(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if len(first.Items) != 1 || first.Items[0].Seq != 0 || first.Next == "" {
			t.Fatal("first filtered byte page")
		}
		q.Cursor = first.Next
		last, err := st.ListItems(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if len(last.Items) != 1 || last.Items[0].Seq != 2 || last.Next != "" {
			t.Fatal("last filtered byte page")
		}
	})
	t.Run("read: attachment references follow the items of the page; a missing one is ErrNotFound", func(t *testing.T) {
		ctx := context.Background()
		st := open(t)
		k := model.SessionKey{Agent: "example", NativeID: "attach"}
		text := "text"
		b := model.Batch{Sessions: []model.Session{{Key: k, Cwd: ptr("/w")}}, Turns: []model.Turn{{Session: k, End: model.TurnOpen}, {Session: k, Seq: 1, End: model.TurnOpen}}}
		for turn := 0; turn < 2; turn++ {
			b.Items = append(b.Items,
				model.Item{Session: k, TurnSeq: turn, Seq: 0, Kind: model.ItemUserMessage, Text: &text},
				model.Item{Session: k, TurnSeq: turn, Seq: 1, Kind: model.ItemToolResult, Text: &text})
			b.Attachments = append(b.Attachments,
				model.Attachment{Session: k, TurnSeq: turn, ItemSeq: 0, Kind: model.AttachmentImage, MediaType: "image/png", Bytes: 1, Data: []byte{1}},
				model.Attachment{Session: k, TurnSeq: turn, ItemSeq: 1, Kind: model.AttachmentImage, MediaType: "image/png", Bytes: 1, Data: []byte{2}})
		}
		mustApply(t, st, store.SourceState{Ref: model.SourceRef{Agent: k.Agent, Path: "/fixture"}}, b)
		p, err := st.ListItems(ctx, store.ItemQuery{Session: k, Kinds: []model.ItemKind{model.ItemUserMessage}, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Attachments) != 1 || p.Attachments[0].Key != (store.AttachmentKey{Session: k, TurnSeq: 0, ItemSeq: 0}) || !p.Attachments[0].Stored {
			t.Fatalf("page attachments %+v", p.Attachments)
		}
		if _, err := st.GetAttachment(ctx, store.AttachmentKey{Session: k, TurnSeq: 5}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing attachment: %v", err)
		}
	})
}
