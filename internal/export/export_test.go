package export_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"asx/internal/export"
	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/testkit"
)

func ptr[T any](v T) *T { return &v }
func seed(t *testing.T, n int) (store.Store, model.SessionKey) {
	t.Helper()
	s := testkit.TempStore(t)
	key := model.SessionKey{Agent: "example", NativeID: "session-example"}
	b := model.Batch{Sessions: []model.Session{{Key: key}}, Turns: []model.Turn{{Session: key, Seq: 0, End: model.TurnUnknown}}, Usage: []model.Usage{{Session: key, Key: "response", InputTokens: ptr(int64(0))}}}
	for i := 0; i < n; i++ {
		text := fmt.Sprintf("body-%04d", i)
		b.Items = append(b.Items, model.Item{Session: key, TurnSeq: 0, Seq: i, Kind: model.ItemAssistantMessage, Text: &text, Bytes: int64(len(text))})
	}
	if err := s.Apply(context.Background(), store.SourceState{Ref: model.SourceRef{Agent: key.Agent, Path: "/fixture.jsonl"}}, b); err != nil {
		t.Fatal(err)
	}
	return s, key
}
func TestJSONStreamsEveryPageAndPreservesUnknown(t *testing.T) {
	s, key := seed(t, store.MaxPageSize+3)
	defer s.Close()
	var out bytes.Buffer
	if err := export.Write(context.Background(), &out, s, key, export.JSON); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		export.Header
		Items []export.Entry `json:"items"`
		Next  *string        `json:"next"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Items) != store.MaxPageSize+3 || len(doc.Turns) != 1 || doc.Turns[0].End != nil || doc.Usage[0].InputTokens == nil || *doc.Usage[0].InputTokens != 0 || doc.Usage[0].OutputTokens != nil {
		t.Fatal("lost pagination or unknown/zero semantics")
	}
	for i, item := range doc.Items {
		if item.Seq != i || item.Text == nil || *item.Text != fmt.Sprintf("body-%04d", i) {
			t.Fatalf("item %d %+v", i, item)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

type failingReader struct {
	store.Reader
	calls int
}

func (r *failingReader) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	r.calls++
	if r.calls > 1 {
		return store.ItemPage{}, io.ErrUnexpectedEOF
	}
	return r.Reader.ListItems(ctx, q)
}
func TestExportFailuresAndCancellation(t *testing.T) {
	s, key := seed(t, store.DefaultPageSize+1)
	defer s.Close()
	for _, format := range []export.Format{export.JSON, export.Markdown} {
		t.Run(string(format), func(t *testing.T) {
			var out bytes.Buffer
			if err := export.Write(context.Background(), &out, s, key, "bad"); !errors.Is(err, errors.ErrUnsupported) || out.Len() != 0 {
				t.Fatal("invalid format produced output")
			}
			if err := export.Write(context.Background(), failingWriter{}, s, key, format); !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("writer error %v", err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := export.Write(ctx, &out, s, key, format); !errors.Is(err, context.Canceled) || out.Len() != 0 {
				t.Fatal("ignored cancellation")
			}
			if err := export.Write(context.Background(), &out, s, model.SessionKey{Agent: "example", NativeID: "missing"}, format); !errors.Is(err, store.ErrNotFound) || out.Len() != 0 {
				t.Fatal("unknown session produced output")
			}
			if err := export.Write(context.Background(), &out, &failingReader{Reader: s}, key, format); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("later page error %v", err)
			}
		})
	}
}
func TestMarkdownIncludesStoredBodiesAndUsage(t *testing.T) {
	s, key := seed(t, 2)
	defer s.Close()
	var out bytes.Buffer
	if err := export.Write(context.Background(), &out, s, key, export.Markdown); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"## Turn 0", "body-0000", "body-0001", "input=0", "output=unknown", "end: unknown"} {
		if !strings.Contains(out.String(), text) {
			t.Errorf("missing %q", text)
		}
	}
}

func TestPortableJSONToolAndMetadata(t *testing.T) {
	s := testkit.TempStore(t)
	defer s.Close()
	key := model.SessionKey{Agent: "example", NativeID: "tool-session"}
	at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.FixedZone("TEST", 3600))
	duration := time.Duration(0)
	b := model.Batch{Sessions: []model.Session{{Key: key, ParentID: ptr("parent"), StartedAt: &at}}, Turns: []model.Turn{{Session: key, End: model.TurnCompleted, StartedAt: &at}},
		Items:     []model.Item{{Session: key, Seq: 0, Kind: model.ItemToolCall, Text: ptr("Read full args"), Bytes: 14}, {Session: key, Seq: 1, Kind: model.ItemToolResult, Text: ptr("Failure output"), Bytes: 14}},
		ToolCalls: []model.ToolCall{{Session: key, ItemSeq: 0, NativeID: ptr("call"), Name: "Read", ArgSummary: ptr("args"), ResultItemSeq: ptr(1), OK: ptr(false), Duration: &duration}},
		Usage:     []model.Usage{{Session: key, Key: "response", CostUSD: ptr(float64(0))}}}
	if err := s.Apply(context.Background(), store.SourceState{Ref: model.SourceRef{Agent: key.Agent, Path: "/tool.jsonl"}}, b); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := export.Write(context.Background(), &out, s, key, export.JSON); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		export.Header
		Items []export.Entry `json:"items"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Session.ParentID == nil || *doc.Session.ParentID != "parent" || doc.Session.StartedAt == nil || doc.Session.StartedAt.Format(time.RFC3339) != "2026-01-01T00:00:00Z" || len(doc.Items) != 2 {
		t.Fatal("metadata lost")
	}
	call := doc.Items[0].ToolCall
	if call == nil || call.NativeID == nil || *call.NativeID != "call" || call.Name != "Read" || call.ResultItemSeq == nil || *call.ResultItemSeq != 1 || call.OK == nil || *call.OK || call.DurationNS == nil || *call.DurationNS != 0 || doc.Items[1].Text == nil || *doc.Items[1].Text != "Failure output" {
		t.Fatal("tool linkage or zero lost")
	}
	if doc.Usage[0].CostUSD == nil || *doc.Usage[0].CostUSD != 0 || doc.Usage[0].OutputTokens != nil {
		t.Fatal("unknown/zero cost lost")
	}
}

type cancelWriter struct{ cancel context.CancelFunc }

func (w cancelWriter) Write(p []byte) (int, error) { w.cancel(); return len(p), nil }
func TestCancellationDuringFinalFlush(t *testing.T) {
	s, key := seed(t, 2)
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := export.Write(ctx, cancelWriter{cancel}, s, key, export.JSON); !errors.Is(err, context.Canceled) {
		t.Fatalf("final cancellation lost: %v", err)
	}
}

type countingReader struct {
	store.Reader
	pages int
}

func (r *countingReader) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	r.pages++
	return r.Reader.ListItems(ctx, q)
}

func TestWriteFailureStopsReadingPages(t *testing.T) {
	s, key := seed(t, 4*store.DefaultPageSize)
	defer s.Close()
	for _, format := range []export.Format{export.JSON, export.Markdown} {
		r := &countingReader{Reader: s}
		if err := export.Write(context.Background(), failingWriter{}, r, key, format); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("%s: writer error %v", format, err)
		}
		if r.pages != 1 {
			t.Fatalf("%s: read %d pages after the output failed", format, r.pages)
		}
	}
}

func TestAttachmentReferencesFollowTheirEntry(t *testing.T) {
	s, key := seed(t, 2)
	name := "plan.pdf"
	if err := s.Apply(context.Background(), store.SourceState{Ref: model.SourceRef{Agent: key.Agent, Path: "/fixture.jsonl"}}, model.Batch{Attachments: []model.Attachment{
		{Session: key, ItemSeq: 1, Kind: model.AttachmentDocument, Name: &name, MediaType: "application/pdf", Bytes: model.MaxAttachmentBytes + 1},
	}}); err != nil {
		t.Fatal(err)
	}
	var md bytes.Buffer
	if err := export.Write(context.Background(), &md, s, key, export.Markdown); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md.String(), "body-0001\n\nAttachment 0: [document: plan.pdf, application/pdf, 5.0 MB, not stored]\n") {
		t.Fatal(md.String())
	}
	var js bytes.Buffer
	if err := export.Write(context.Background(), &js, s, key, export.JSON); err != nil {
		t.Fatal(err)
	}
	if strings.Count(js.String(), `"attachments"`) != 1 || !strings.Contains(js.String(), `"attachments":[{"index":0,"kind":"document","name":"plan.pdf","media_type":"application/pdf","bytes":5242881,"stored":false}]`) {
		t.Fatal(js.String())
	}
}

func TestAttachmentLabelsNameTheLocalFileOfReferences(t *testing.T) {
	name, path := "plan.docx", "/Users/me/Downloads/plan.docx"
	ref := export.Attachment{Kind: "document", Name: &name, MediaType: "application/msword", Path: &path}
	if got := ref.Label(); got != "[document: plan.docx, application/msword, local file /Users/me/Downloads/plan.docx]" {
		t.Errorf("reference label %q", got)
	}
	ref.Bytes = 2048
	if got := ref.Label(); got != "[document: plan.docx, application/msword, 2.0 KB, local file /Users/me/Downloads/plan.docx]" {
		t.Errorf("reference label with size %q", got)
	}
}
