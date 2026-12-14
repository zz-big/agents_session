package readview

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
	"unicode/utf8"

	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/testkit"
)

func ptr[T any](v T) *T { return &v }

type testReader struct {
	forbidResults bool
	store.Store
	pages, gets int
	mutate      func()
	failPage    int
	tiny        bool
}

func (r *testReader) GetSession(ctx context.Context, k model.SessionKey) (store.SessionDetail, error) {
	r.gets++
	return r.Store.GetSession(ctx, k)
}
func (r *testReader) ListItems(ctx context.Context, q store.ItemQuery) (store.ItemPage, error) {
	r.pages++
	if r.forbidResults && (len(q.Kinds) != 2 || q.Kinds[0] != model.ItemUserMessage || q.Kinds[1] != model.ItemAssistantMessage) {
		return store.ItemPage{}, errors.New("default read requested non-default kinds")
	}
	if r.pages == 2 && r.mutate != nil {
		r.mutate()
	}
	if r.pages == r.failPage {
		return store.ItemPage{}, io.ErrUnexpectedEOF
	}
	if r.tiny {
		q.Limit = 1
	}
	return r.Store.ListItems(ctx, q)
}

var testKey = model.SessionKey{Agent: "example", NativeID: "history"}
var testState = store.SourceState{Ref: model.SourceRef{Agent: "example", Path: "/fixture"}}

func seed(t *testing.T, n int, items bool) *testReader {
	t.Helper()
	s := testkit.TempStore(t)
	t.Cleanup(func() { s.Close() })
	b := model.Batch{Sessions: []model.Session{{Key: testKey, Cwd: ptr("/work/example"), LastActiveAt: ptr(time.Unix(1, 0))}}}
	for i := 0; i < n; i++ {
		b.Turns = append(b.Turns, model.Turn{Session: testKey, Seq: i, End: model.TurnCompleted})
		if items {
			text := fmt.Sprintf("reply-%d", i)
			b.Items = append(b.Items, model.Item{Session: testKey, TurnSeq: i, Kind: model.ItemAssistantMessage, Text: &text})
		}
	}
	apply(t, s, b)
	return &testReader{Store: s}
}
func apply(t *testing.T, s store.Writer, b model.Batch) {
	t.Helper()
	if err := s.Apply(context.Background(), testState, b); err != nil {
		t.Fatal(err)
	}
}

type result struct {
	Header
	Omitted    *Omission      `json:"omitted"`
	Turns      []Turn         `json:"turns"`
	Redactions map[string]int `json:"redactions"`
	Changed    bool           `json:"changed"`
}

func output(t *testing.T, r store.Reader, o Options) (result, string) {
	t.Helper()
	var b bytes.Buffer
	if err := Write(context.Background(), &b, r, []model.SessionKey{testKey}, o); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Sessions []result `json:"sessions"`
	}
	if o.JSON {
		if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
			t.Fatal(err, b.String())
		}
		return doc.Sessions[0], b.String()
	}
	return result{}, b.String()
}
func TestSelectionFinalReplyAndExpansions(t *testing.T) {
	r := seed(t, 3, false)
	b := model.Batch{Turns: []model.Turn{{Session: testKey, Seq: 1, End: model.TurnInterrupted}}, Items: []model.Item{
		{Session: testKey, Seq: 0, Kind: model.ItemUserMessage, Text: ptr("input")},
		{Session: testKey, Seq: 1, Kind: model.ItemAssistantMessage, Text: ptr("intermediate")},
		{Session: testKey, Seq: 2, Kind: model.ItemReasoning, Text: ptr("reasoning")},
		{Session: testKey, Seq: 3, Kind: model.ItemToolCall, Text: ptr("raw call")},
		{Session: testKey, Seq: 4, Kind: model.ItemToolResult, Text: ptr("result body")},
		{Session: testKey, Seq: 5, Kind: model.ItemAssistantMessage, Text: ptr("final")},
		{Session: testKey, TurnSeq: 1, Kind: model.ItemToolCall, Text: ptr("tool-only")},
	}, ToolCalls: []model.ToolCall{{Session: testKey, ItemSeq: 3, Name: "Read", ArgSummary: ptr("file"), OK: ptr(true)}}}
	apply(t, r.Store, b)
	r.tiny = true
	r.forbidResults = true
	got, text := output(t, r, Options{Turn: -1, JSON: true})
	if len(got.Turns) != 3 || len(got.Turns[0].Items) != 2 || *got.Turns[0].Items[1].Text != "final" || !got.Turns[1].NoReply || !got.Turns[2].NoReply || *got.Turns[1].End != "interrupted" {
		t.Fatal("selection", text)
	}
	for _, forbidden := range []string{"reasoning", "result body", "intermediate", "resume"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("leaked %s", forbidden)
		}
	}
	r.forbidResults = false
	got, _ = output(t, r, Options{Turn: -1, JSON: true, Tools: true, AllReplies: true})
	if len(got.Turns[0].Items) != 4 || *got.Turns[0].Items[2].Text != "Read file [OK]" {
		t.Fatal("expansions")
	}
	got, _ = output(t, r, Options{Turn: 0, Full: true, JSON: true, ItemBytes: 1, SessionBytes: 1})
	if len(got.Turns) != 1 || len(got.Turns[0].Items) != 6 || got.Turns[0].Items[5].Truncated {
		t.Fatal("full limits")
	}
}
func TestWindowBudgetEmptyAndOversizedTurns(t *testing.T) {
	r := seed(t, 5, true)
	got, _ := output(t, r, Options{Turn: -1, JSON: true, SessionBytes: 150})
	if len(got.Turns) != 2 || got.Turns[0].Seq != 3 || got.Turns[1].Seq != 4 || got.Omitted.Count != 3 {
		t.Fatalf("window %+v", got)
	}
	r = seed(t, 2000, false)
	got, _ = output(t, r, Options{Turn: -1, JSON: true, SessionBytes: 128})
	if len(got.Turns) != 2 || got.Omitted.Count != 1998 {
		t.Fatal("empty turns unbounded")
	}
	r = seed(t, 1, true)
	got, _ = output(t, r, Options{Turn: -1, JSON: true, SessionBytes: 1})
	if len(got.Turns) != 1 || got.Omitted != nil {
		t.Fatal("oversized turn lost")
	}
}
func TestRedactionBeforeCutAndHeaderCoverage(t *testing.T) {
	r := seed(t, 1, false)
	secret := "token=example-secret-value"
	private := "-----BEGIN PRIVATE KEY-----\n" + strings.Repeat("fake\n", 100) + "-----END PRIVATE KEY-----"
	apply(t, r.Store, model.Batch{Sessions: []model.Session{{Key: testKey, Cwd: &secret, Branch: &secret}}, Items: []model.Item{{Session: testKey, Kind: model.ItemUserMessage, Text: &private}, {Session: testKey, Seq: 1, Kind: model.ItemAssistantMessage, Text: ptr(secret)}}})
	got, text := output(t, r, Options{Turn: -1, JSON: true, ItemBytes: 30})
	if strings.Contains(text, "example-secret-value") || strings.Contains(text, "BEGIN PRIVATE") || got.Redactions["private_key"] != 1 || got.Redactions["assignment"] != 3 {
		t.Fatal("redaction", text)
	}
	_, raw := output(t, r, Options{Turn: -1, JSON: true, Raw: true, ItemBytes: 30})
	if !strings.Contains(raw, "example-secret-value") {
		t.Fatal("raw")
	}
	value := string([]rune{0x4f60, 0x597d}) + "suffix"
	cleaned, n, _ := clean(value, 4, false)
	if !utf8.ValidString(cleaned) || len(cleaned) != 3 || n != len(value) {
		t.Fatal("UTF-8 cut")
	}
	v, n, c := clean("prefix "+secret, 15, false)
	if strings.Contains(v, "[red") || n <= len(v) || len(c) != 0 {
		t.Fatal("partial marker counted", v)
	}
	key := testKey
	key.NativeID = secret
	if readCommand(key, 0, Options{}) != nil {
		t.Fatal("command leaked ID")
	}
}
func TestVisibleChangeRetriesAndFullDoesNot(t *testing.T) {
	for _, full := range []bool{false, true} {
		r := seed(t, 3, true)
		r.tiny = true
		r.mutate = func() {
			apply(t, r.Store, model.Batch{Titles: []model.SessionTitle{{Session: testKey, Title: "changed"}}})
		}
		o := Options{Turn: -1, JSON: true}
		if full {
			o.Turn = 0
			o.Full = true
			apply(t, r.Store, model.Batch{Items: []model.Item{{Session: testKey, TurnSeq: 0, Seq: 1, Kind: model.ItemAssistantMessage, Text: ptr("second")}}})
		}
		got, text := output(t, r, o)
		if !got.Changed {
			t.Fatal("change not reported", text)
		}
		want := 4
		if full {
			want = 2
		}
		if r.gets != want {
			t.Fatalf("full=%v gets=%d", full, r.gets)
		}
	}
}
func TestSameMetadataReplacementIsDocumentedLimit(t *testing.T) {
	r := seed(t, 3, true)
	r.tiny = true
	r.mutate = func() {
		apply(t, r.Store, model.Batch{Items: []model.Item{{Session: testKey, TurnSeq: 1, Kind: model.ItemAssistantMessage, Text: ptr("other-1")}}})
	}
	got, _ := output(t, r, Options{Turn: -1, JSON: true})
	if got.Changed || *got.Turns[0].Items[0].Text != "reply-0" || *got.Turns[1].Items[0].Text != "other-1" {
		t.Fatal("limit changed")
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestFailuresCancellationAndNoNextSessionRead(t *testing.T) {
	r := seed(t, 3, true)
	r.tiny = true
	keys := []model.SessionKey{testKey, {Agent: "example", NativeID: "next"}}
	for _, full := range []bool{false, true} {
		r.pages = 0
		r.gets = 0
		o := Options{Turn: -1, JSON: true}
		if full {
			o.Full = true
			o.Turn = 0
		}
		err := Write(context.Background(), brokenWriter{}, r, keys, o)
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
		if full && r.pages != 1 {
			t.Fatal("read after write failure")
		}
		if !full && r.gets != 2 {
			t.Fatal("next reference read")
		}
	}
	r = seed(t, 3, true)
	r.tiny = true
	r.failPage = 2
	var b bytes.Buffer
	if err := Write(context.Background(), &b, r, []model.SessionKey{testKey}, Options{Turn: -1, JSON: true}); !errors.Is(err, io.ErrUnexpectedEOF) || b.Len() != 0 {
		t.Fatal("partial window on read error", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Write(ctx, &b, r, keys, Options{Turn: -1}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestWindowAndFullMutationBoundaries(t *testing.T) {
	for _, mode := range []string{"new-turn", "older-turn", "reset"} {
		t.Run(mode, func(t *testing.T) {
			r := seed(t, 3, true)
			r.tiny = true
			r.mutate = func() {
				b := model.Batch{Sessions: []model.Session{{Key: testKey, LastActiveAt: ptr(time.Unix(2, 0))}}}
				switch mode {
				case "new-turn":
					b.Turns = []model.Turn{{Session: testKey, Seq: 3, End: model.TurnOpen}}
					b.Items = []model.Item{{Session: testKey, TurnSeq: 3, Kind: model.ItemUserMessage, Text: ptr("new")}}
				case "older-turn":
					b.Items = []model.Item{{Session: testKey, TurnSeq: 0, Seq: 1, Kind: model.ItemUserMessage, Text: ptr("late")}}
				case "reset":
					if err := r.ResetSource(context.Background(), testState.Ref); err != nil {
						t.Fatal(err)
					}
					for i := 0; i < 3; i++ {
						b.Turns = append(b.Turns, model.Turn{Session: testKey, Seq: i})
						b.Items = append(b.Items, model.Item{Session: testKey, TurnSeq: i, Kind: model.ItemAssistantMessage, Text: ptr("reset")})
					}
				}
				apply(t, r.Store, b)
			}
			got, _ := output(t, r, Options{Turn: -1, JSON: true, SessionBytes: 150})
			if !got.Changed || r.gets != 4 {
				t.Fatal("retry")
			}
			cost := 0
			prev := -1
			for _, turn := range got.Turns {
				if turn.Seq <= prev {
					t.Fatal("order")
				}
				prev = turn.Seq
				cost += TurnCost
				for _, item := range turn.Items {
					if item.Text != nil {
						cost += len(*item.Text)
					}
				}
			}
			if len(got.Turns) > 1 && cost > 150 {
				t.Fatal("budget")
			}
		})
	}
}

type cancelOnWrite struct {
	cancel context.CancelFunc
	bytes.Buffer
}

func (w *cancelOnWrite) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	w.cancel()
	return n, err
}
func TestWindowCancellationDuringOutputStopsWithinTurn(t *testing.T) {
	for _, wireJSON := range []bool{false, true} {
		r := seed(t, 1, false)
		b := model.Batch{}
		for i := 0; i < 3000; i++ {
			text := fmt.Sprintf("reply-%04d %s", i, strings.Repeat("x", 64))
			b.Items = append(b.Items, model.Item{Session: testKey, Seq: i, Kind: model.ItemAssistantMessage, Text: &text})
		}
		apply(t, r.Store, b)
		ctx, cancel := context.WithCancel(context.Background())
		w := &cancelOnWrite{cancel: cancel}
		keys := []model.SessionKey{testKey, {Agent: "example", NativeID: "next"}}
		err := Write(ctx, w, r, keys, Options{Turn: -1, AllReplies: true, JSON: wireJSON})
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("json=%v: %v", wireJSON, err)
		}
		if !strings.Contains(w.String(), "reply-0000") || strings.Contains(w.String(), "reply-0100") {
			t.Fatalf("json=%v: output continued after cancellation (%d bytes)", wireJSON, w.Len())
		}
		if r.gets != 2 {
			t.Fatal("next session was read after cancellation")
		}
	}
}

type cancelAfterSelection struct {
	*testReader
	cancel context.CancelFunc
}

func (r *cancelAfterSelection) GetSession(ctx context.Context, key model.SessionKey) (store.SessionDetail, error) {
	detail, err := r.testReader.GetSession(ctx, key)
	if r.gets == 2 {
		r.cancel()
	}
	return detail, err
}
func TestWindowCancellationBeforeOutputLeavesEmpty(t *testing.T) {
	r := seed(t, 1, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &cancelAfterSelection{testReader: r, cancel: cancel}
	var out bytes.Buffer
	err := Write(ctx, &out, reader, []model.SessionKey{testKey}, Options{Turn: -1, JSON: true})
	if !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatalf("selection cancellation: %v, bytes=%d", err, out.Len())
	}
}

func TestFinalReplyKeepsItsPositionAmongToolCalls(t *testing.T) {
	r := seed(t, 1, false)
	apply(t, r.Store, model.Batch{Turns: []model.Turn{{Session: testKey, Seq: 0, End: model.TurnInterrupted}}, Items: []model.Item{
		{Session: testKey, Seq: 0, Kind: model.ItemUserMessage, Text: ptr("input")},
		{Session: testKey, Seq: 1, Kind: model.ItemToolCall, Text: ptr("first call")},
		{Session: testKey, Seq: 2, Kind: model.ItemAssistantMessage, Text: ptr("early")},
		{Session: testKey, Seq: 3, Kind: model.ItemAssistantMessage, Text: ptr("final")},
		{Session: testKey, Seq: 4, Kind: model.ItemToolCall, Text: ptr("late call")},
	}, ToolCalls: []model.ToolCall{
		{Session: testKey, ItemSeq: 1, Name: "Read"},
		{Session: testKey, ItemSeq: 4, Name: "Edit"},
	}})
	got, text := output(t, r, Options{Turn: -1, JSON: true, Tools: true})
	var seqs []int
	for _, item := range got.Turns[0].Items {
		seqs = append(seqs, item.Seq)
	}
	if fmt.Sprint(seqs) != "[0 1 3 4]" {
		t.Fatalf("items %v, want the final reply between the tool calls\n%s", seqs, text)
	}
}

func TestAttachmentsAreListedUnderTheirItemWithRedactedNames(t *testing.T) {
	r := seed(t, 1, false)
	name := "token=example-secret-value"
	apply(t, r.Store, model.Batch{
		Items: []model.Item{{Session: testKey, Kind: model.ItemUserMessage, Text: ptr("")}},
		Attachments: []model.Attachment{
			{Session: testKey, Kind: model.AttachmentImage, MediaType: "image/png", Bytes: 2048, Data: []byte("png")},
			{Session: testKey, Index: 1, Kind: model.AttachmentDocument, Name: &name, MediaType: "text/plain", Bytes: model.MaxAttachmentBytes + 1},
		},
	})
	_, text := output(t, r, Options{Turn: -1, ItemBytes: DefaultItemBytes, SessionBytes: DefaultSessionBytes})
	if !strings.Contains(text, "  [0] user_message: \n      [image: image/png, 2.0 KB]\n      [document: token=[redacted:assignment], text/plain, 5.0 MB, not stored]\n") {
		t.Fatal(text)
	}
	got, _ := output(t, r, Options{Turn: -1, JSON: true, ItemBytes: DefaultItemBytes, SessionBytes: DefaultSessionBytes})
	if items := got.Turns[0].Items; len(items) != 1 || len(items[0].Attachments) != 2 || got.Redactions["assignment"] != 1 {
		t.Fatalf("json %+v", got)
	}
	_, raw := output(t, r, Options{Turn: -1, Raw: true, ItemBytes: DefaultItemBytes, SessionBytes: DefaultSessionBytes})
	if !strings.Contains(raw, name) {
		t.Fatal(raw)
	}
}

func TestAttachmentLinesCountTowardTheSessionBudget(t *testing.T) {
	r := seed(t, 3, false)
	var b model.Batch
	for turn := 0; turn < 3; turn++ {
		b.Items = append(b.Items, model.Item{Session: testKey, TurnSeq: turn, Kind: model.ItemUserMessage, Text: ptr("")})
		for index := 0; index < 10; index++ {
			b.Attachments = append(b.Attachments, model.Attachment{Session: testKey, TurnSeq: turn, Index: index, Kind: model.AttachmentImage, MediaType: "image/png", Bytes: 2048, Data: []byte("png")})
		}
	}
	apply(t, r.Store, b)
	got, _ := output(t, r, Options{Turn: -1, JSON: true, ItemBytes: DefaultItemBytes, SessionBytes: 400})
	if len(got.Turns) != 1 || got.Turns[0].Seq != 2 || got.Omitted == nil || got.Omitted.Count != 2 {
		t.Fatalf("window %+v", got)
	}
}

func TestWindowReadsBackwardAndStopsOnceTheBudgetIsFull(t *testing.T) {
	r := seed(t, 200, true)
	r.tiny = true
	got, _ := output(t, r, Options{Turn: -1, JSON: true, SessionBytes: 150})
	if len(got.Turns) != 2 || got.Turns[0].Seq != 198 || got.Omitted.Count != 198 || got.Omitted.First != 0 || got.Omitted.Last != 197 {
		t.Fatalf("window %+v", got)
	}
	if r.pages > 4 {
		t.Fatalf("read %d pages for a two-turn window", r.pages)
	}
	if got.Omitted.ReadCommand == nil || !strings.Contains(*got.Omitted.ReadCommand, "'--before' '198'") {
		t.Fatalf("read command %v", got.Omitted.ReadCommand)
	}
}

func TestBeforeEndsTheWindowAtThatTurn(t *testing.T) {
	r := seed(t, 5, true)
	before := 3
	got, _ := output(t, r, Options{Turn: -1, Before: &before, JSON: true, SessionBytes: 150})
	if len(got.Turns) != 2 || got.Turns[0].Seq != 1 || got.Turns[1].Seq != 2 || got.Omitted.Count != 1 || got.Omitted.Last != 0 {
		t.Fatalf("window %+v", got)
	}
	before = 0
	got, _ = output(t, r, Options{Turn: -1, Before: &before, JSON: true})
	if len(got.Turns) != 0 || got.Omitted != nil {
		t.Fatalf("before the first turn %+v", got)
	}
	var b bytes.Buffer
	if err := Write(context.Background(), &b, r, []model.SessionKey{testKey}, Options{Turn: 1, Before: &before}); err == nil {
		t.Fatal("--turn with --before accepted")
	}
}
