package storetest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/store"
)

type Snapshot struct {
	Sessions    []Content
	Diagnostics []model.Diagnostic
}

type Content struct {
	store.SessionDetail
	Items       []model.Item
	Attachments []model.Attachment
}

func ReadSession(ctx context.Context, r store.Reader, key model.SessionKey) (Content, error) {
	d, err := r.GetSession(ctx, key)
	if err != nil {
		return Content{}, err
	}
	c := Content{SessionDetail: d}
	q := store.ItemQuery{Session: key, Limit: store.MaxPageSize}
	for {
		page, err := r.ListItems(ctx, q)
		if err != nil {
			return Content{}, err
		}
		c.Items = append(c.Items, page.Items...)
		for _, ref := range page.Attachments {
			v, err := r.GetAttachment(ctx, ref.Key)
			if err != nil {
				return Content{}, err
			}
			if !sameRef(refOf(v), ref) {
				return Content{}, fmt.Errorf("storetest: attachment reference %+v does not describe stored %+v", ref, refOf(v))
			}
			c.Attachments = append(c.Attachments, v)
		}
		if page.Next == "" {
			return c, nil
		}
		q.Cursor = page.Next
	}
}

func ListAll(ctx context.Context, r store.Reader, f store.SessionFilter) ([]store.SessionSummary, error) {
	var out []store.SessionSummary
	q := store.SessionQuery{Filter: f, Limit: store.MaxPageSize}
	for {
		page, err := r.ListSessions(ctx, q)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Sessions...)
		if page.Next == "" {
			return out, nil
		}
		q.Cursor = page.Next
	}
}

func Dump(t testing.TB, r store.ReadOnly) Snapshot {
	t.Helper()
	ctx := context.Background()
	list, err := ListAll(ctx, r, store.SessionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var snap Snapshot
	for _, s := range list {
		c, err := ReadSession(ctx, r, s.Session.Key)
		if err != nil {
			t.Fatal(err)
		}
		snap.Sessions = append(snap.Sessions, c)
	}
	diags, err := r.Diagnostics(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diags {
		d.At = time.Time{}
		snap.Diagnostics = append(snap.Diagnostics, d)
	}
	return snap
}

var (
	srcA = model.SourceRef{Agent: "a", Path: "/a.jsonl"}
	srcB = model.SourceRef{Agent: "b", Path: "/b.jsonl"}
	stA  = store.SourceState{Ref: srcA, Fingerprint: model.Fingerprint("10:1"), Cursor: model.Cursor("c1"), ParserVersion: 1}
	stB  = store.SourceState{Ref: srcB, ParserVersion: 1}
)

func Run(t *testing.T, open func(t *testing.T) store.Store) {
	ctx := context.Background()

	t.Run("every field round-trips, set and unknown", func(t *testing.T) {
		st := open(t)
		full, sparse := fullBatch("s1", srcA), sparseBatch("s2", srcA)
		mustApply(t, st, stA, full)
		mustApply(t, st, stA, sparse)
		for _, b := range []model.Batch{full, sparse} {
			got, err := ReadSession(ctx, st, b.Sessions[0].Key)
			if err != nil {
				t.Fatal(err)
			}
			equal(t, normTimes(got), normTimes(detailOf(b)))
		}
		got, ok, err := st.SourceState(ctx, srcA)
		if err != nil || !ok {
			t.Fatalf("source state: ok=%v err=%v", ok, err)
		}
		equal(t, got.Cursor, stA.Cursor)
		equal(t, got.ParserVersion, stA.ParserVersion)
		equal(t, got.Fingerprint, stA.Fingerprint)
	})

	t.Run("apply with a cancelled context writes nothing", func(t *testing.T) {
		st := open(t)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if err := st.Apply(cctx, stA, fullBatch("s1", srcA)); err == nil {
			t.Fatal("Apply with a cancelled context succeeded")
		}
		equal(t, len(Dump(t, st).Sessions), 0)
		if _, ok, _ := st.SourceState(ctx, srcA); ok {
			t.Fatal("source state written despite cancelled context")
		}
	})

	t.Run("changing the input after Apply does not change stored data", func(t *testing.T) {
		st := open(t)
		b := fullBatch("s1", srcA)
		state := stA
		state.Cursor = append(model.Cursor(nil), stA.Cursor...)
		mustApply(t, st, state, b)
		*b.Sessions[0].Cwd = "changed"
		b.Titles[0].Title = "changed"
		*b.Turns[0].Model = "changed"
		*b.Items[0].Text = "changed"
		*b.Items[1].Call.Args = "changed"
		b.Items[2].Result.CallSeq = 7
		*b.Usage[0].InputTokens = 999
		state.Cursor[0] = 'X'
		assertStored(t, st, fullBatch("s1", srcA), stA.Cursor)
	})

	t.Run("changing a read result does not change stored data", func(t *testing.T) {
		st := open(t)
		mustApply(t, st, stA, fullBatch("s1", srcA))
		got, err := ReadSession(ctx, st, model.SessionKey{Agent: srcA.Agent, NativeID: "s1"})
		if err != nil {
			t.Fatal(err)
		}
		*got.Session.Cwd = "changed"
		*got.Title = "changed"
		*got.Turns[0].Model = "changed"
		*got.Items[0].Text = "changed"
		*got.Items[1].Call.Args = "changed"
		*got.Usage[0].InputTokens = 999
		list, _ := ListAll(ctx, st, store.SessionFilter{})
		*list[0].Session.Cwd = "changed"
		*list[0].Title = "changed"
		gs, _, _ := st.SourceState(ctx, srcA)
		gs.Cursor[0] = 'Y'
		assertStored(t, st, fullBatch("s1", srcA), stA.Cursor)
	})

	t.Run("missing session is ErrNotFound", func(t *testing.T) {
		st := open(t)
		_, err := st.GetSession(ctx, model.SessionKey{Agent: "a", NativeID: "nope"})
		if !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("err = %v, want store.ErrNotFound", err)
		}
		if _, ok, err := st.SourceState(ctx, srcA); ok || err != nil {
			t.Fatalf("missing source state: ok=%v err=%v", ok, err)
		}
	})

	t.Run("applying the same batch twice changes nothing", func(t *testing.T) {
		st := open(t)
		b := fullBatch("s1", srcA)
		mustApply(t, st, stA, b)
		first := Dump(t, st)
		mustApply(t, st, stA, b)
		equal(t, Dump(t, st), first)
		equal(t, len(first.Diagnostics), 1)
	})

	t.Run("re-applied records replace stored ones", func(t *testing.T) {
		st := open(t)
		b := fullBatch("s1", srcA)
		mustApply(t, st, stA, b)
		b.Turns[0].End = model.TurnInterrupted
		b.Usage[0].OutputTokens = ptr(int64(99))
		mustApply(t, st, stA, model.Batch{Turns: b.Turns, Usage: b.Usage})
		got, err := st.GetSession(ctx, b.Sessions[0].Key)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, got.Turns[0].End, model.TurnInterrupted)
		equal(t, *got.Usage[0].OutputTokens, int64(99))
		equal(t, len(got.Usage), 1)
	})

	t.Run("records repeated within one batch: the last wins, diagnostics keep the first", func(t *testing.T) {
		final, stale := fullBatch("s1", srcA), fullBatch("s1", srcA)
		stale.Sessions[0].Cwd = ptr("/stale")
		stale.Turns[0].End = model.TurnOpen
		for i := range stale.Items {
			stale.Items[i].Text = ptr("stale")
		}
		stale.Items[1].Call.Name = "stale"
		stale.Usage[0].OutputTokens = ptr(int64(0))
		stale.Titles[0].Title = "stale"
		for i := range stale.Attachments {
			stale.Attachments[i].MediaType = "stale/x"
		}
		stale.Diagnostics[0].Message = "stale"
		repeated := model.Batch{
			Sessions:    append(stale.Sessions, final.Sessions...),
			Turns:       append(stale.Turns, final.Turns...),
			Items:       append(stale.Items, final.Items...),
			Usage:       append(stale.Usage, final.Usage...),
			Titles:      append(stale.Titles, final.Titles...),
			Attachments: append(stale.Attachments, final.Attachments...),
			Diagnostics: append(stale.Diagnostics, final.Diagnostics...),
		}
		got, want := open(t), open(t)
		mustApply(t, got, stA, repeated)
		final.Diagnostics = stale.Diagnostics
		mustApply(t, want, stA, final)
		equal(t, Dump(t, got), Dump(t, want))
	})

	t.Run("sources differing only by unit are separate", func(t *testing.T) {
		st := open(t)
		u1 := model.SourceRef{Agent: "db", Path: "/db.sqlite", Unit: "u1"}
		u2 := model.SourceRef{Agent: "db", Path: "/db.sqlite", Unit: "u2"}
		mustApply(t, st, store.SourceState{Ref: u1, Fingerprint: "f1", ParserVersion: 1}, fullBatch("s1", u1))
		mustApply(t, st, store.SourceState{Ref: u2, Fingerprint: "f2", ParserVersion: 1}, fullBatch("s2", u2))
		if err := st.MarkSourceError(ctx, u2, "busy"); err != nil {
			t.Fatal(err)
		}
		got, ok, err := st.SourceState(ctx, u1)
		if err != nil || !ok {
			t.Fatalf("source state: ok=%v err=%v", ok, err)
		}
		equal(t, got.Fingerprint, model.Fingerprint("f1"))
		equal(t, got.LastError == nil, true)
		errs, _ := st.SourceErrors(ctx, 0)
		equal(t, errs, []store.SourceError{{Ref: u2, Error: "busy"}})
		if err := st.ResetSource(ctx, u1); err != nil {
			t.Fatal(err)
		}
		snap := Dump(t, st)
		equal(t, len(snap.Sessions), 1)
		equal(t, snap.Sessions[0].Session.Key.NativeID, "s2")
		equal(t, snap.Diagnostics[0].Source, u2)
	})

	t.Run("replace drops the source's old rows and writes the batch atomically", func(t *testing.T) {
		st := open(t)
		mustApply(t, st, stA, fullBatch("s1", srcA))
		mustApply(t, st, stB, fullBatch("s2", srcB))
		next := store.SourceState{Ref: srcA, Fingerprint: "f2", ParserVersion: 2}
		if err := st.Replace(ctx, next, sparseBatch("s3", srcA)); err != nil {
			t.Fatal(err)
		}
		snap := Dump(t, st)
		var keys []string
		for _, s := range snap.Sessions {
			keys = append(keys, s.Session.Key.NativeID)
		}
		equal(t, keys, []string{"s2", "s3"})
		got, _, _ := st.SourceState(ctx, srcA)
		equal(t, got.Fingerprint, next.Fingerprint)
		equal(t, got.Cursor == nil, true)
		equal(t, got.ParserVersion, 2)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if err := st.Replace(cctx, stA, model.Batch{}); err == nil {
			t.Fatal("Replace with a cancelled context succeeded")
		}
		equal(t, len(Dump(t, st).Sessions), 2)
	})

	t.Run("reset removes only that source", func(t *testing.T) {
		st := open(t)
		mustApply(t, st, stA, fullBatch("s1", srcA))
		mustApply(t, st, stB, fullBatch("s2", srcB))
		if err := st.ResetSource(ctx, srcA); err != nil {
			t.Fatal(err)
		}
		snap := Dump(t, st)
		equal(t, len(snap.Sessions), 1)
		equal(t, snap.Sessions[0].Session.Key.NativeID, "s2")
		equal(t, len(snap.Diagnostics), 1)
		equal(t, snap.Diagnostics[0].Source, srcB)
		if _, ok, _ := st.SourceState(ctx, srcA); ok {
			t.Fatal("state of reset source still present")
		}
	})

	t.Run("source error keeps position until next apply", func(t *testing.T) {
		st := open(t)
		mustApply(t, st, stA, fullBatch("s1", srcA))
		if err := st.MarkSourceError(ctx, srcA, "busy"); err != nil {
			t.Fatal(err)
		}
		got, _, _ := st.SourceState(ctx, srcA)
		if got.LastError == nil || *got.LastError != "busy" {
			t.Fatalf("last error = %v", got.LastError)
		}
		equal(t, got.Cursor, stA.Cursor)
		equal(t, got.Fingerprint, stA.Fingerprint)
		mustApply(t, st, stA, model.Batch{})
		got, _, _ = st.SourceState(ctx, srcA)
		if got.LastError != nil {
			t.Fatal("last error not cleared by apply")
		}
	})

	t.Run("counts and source errors match the stored records", func(t *testing.T) {
		st := open(t)
		empty, err := st.Counts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, empty, store.Counts{})
		mustApply(t, st, stA, fullBatch("s1", srcA))
		mustApply(t, st, stB, fullBatch("s2", srcB))
		for _, e := range []struct {
			ref model.SourceRef
			msg string
		}{{srcB, "locked"}, {srcA, "busy"}} {
			if err := st.MarkSourceError(ctx, e.ref, e.msg); err != nil {
				t.Fatal(err)
			}
		}
		snap := Dump(t, st)
		got, err := st.Counts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, got, store.Counts{Sources: 2, SourcesWithErrors: 2, Sessions: len(snap.Sessions), Diagnostics: len(snap.Diagnostics)})
		errs, err := st.SourceErrors(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, errs, []store.SourceError{{Ref: srcA, Error: "busy"}, {Ref: srcB, Error: "locked"}})
		errs, _ = st.SourceErrors(ctx, 1)
		equal(t, errs, []store.SourceError{{Ref: srcA, Error: "busy"}})
		mustApply(t, st, stA, model.Batch{})
		got, _ = st.Counts(ctx)
		equal(t, got.SourcesWithErrors, 1)
		errs, _ = st.SourceErrors(ctx, 0)
		equal(t, errs, []store.SourceError{{Ref: srcB, Error: "locked"}})
	})

	t.Run("diagnostics keep first-seen time and code; newest first; limit", func(t *testing.T) {
		st := open(t)
		d1 := model.Diagnostic{Source: srcA, Key: "1", Code: model.DiagnosticBadRecord, Message: "bad", At: ts(1)}
		d2 := model.Diagnostic{Source: srcA, Key: "2", Code: model.DiagnosticUnknownRecord, Message: "bad", At: ts(5)}
		mustApply(t, st, stA, model.Batch{Diagnostics: []model.Diagnostic{d1, d2}})
		d1.At = ts(9)
		d1.Code = model.DiagnosticBadAttachment
		mustApply(t, st, stA, model.Batch{Diagnostics: []model.Diagnostic{d1}})
		got, err := st.Diagnostics(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, keys(got), []string{"2", "1"})
		equal(t, got[1].At.Equal(ts(1)), true)
		equal(t, got[1].Code, model.DiagnosticBadRecord)
		equal(t, got[0].Code, model.DiagnosticUnknownRecord)
		got, _ = st.Diagnostics(ctx, 1)
		equal(t, keys(got), []string{"2"})
	})

	t.Run("list filters and order", func(t *testing.T) {
		st := open(t)
		add := func(src model.SourceRef, id string, at *time.Time, repo *string) {
			key := model.SessionKey{Agent: src.Agent, NativeID: id}
			mustApply(t, st, store.SourceState{Ref: src, ParserVersion: 1}, model.Batch{
				Sessions: []model.Session{{Key: key, Cwd: ptr("/w"), LastActiveAt: at, RepoID: repo}},
			})
		}
		add(srcA, "old", ptr(ts(10)), ptr("r1"))
		add(srcA, "mid", ptr(ts(20)), ptr("r2"))
		add(srcB, "mid", ptr(ts(20)), ptr("r1"))
		add(srcA, "new", ptr(ts(30)), nil)
		add(srcA, "unknown", nil, ptr("r1"))

		list := func(f store.SessionFilter) []string {
			t.Helper()
			got, err := ListAll(ctx, st, f)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, s := range got {
				ids = append(ids, string(s.Session.Key.Agent)+"/"+s.Session.Key.NativeID)
			}
			return ids
		}
		equal(t, list(store.SessionFilter{}), []string{"a/new", "a/mid", "b/mid", "a/old", "a/unknown"})
		equal(t, list(store.SessionFilter{Agents: []model.Agent{"b"}}), []string{"b/mid"})
		equal(t, list(store.SessionFilter{RepoID: ptr("r1")}), []string{"b/mid", "a/old", "a/unknown"})
		equal(t, list(store.SessionFilter{Since: ptr(ts(20))}), []string{"a/new", "a/mid", "b/mid"})
		equal(t, list(store.SessionFilter{Until: ptr(ts(20))}), []string{"a/old"})
	})

	t.Run("list filters by branch, model and subagent", func(t *testing.T) {
		st := open(t)
		k := func(id string) model.SessionKey { return model.SessionKey{Agent: "a", NativeID: id} }
		mustApply(t, st, stA, model.Batch{
			Sessions: []model.Session{
				{Key: k("main"), Cwd: ptr("/w"), Branch: ptr("main"), LastActiveAt: ptr(ts(3))},
				{Key: k("child"), Branch: ptr("dev"), ParentID: ptr("main"), LastActiveAt: ptr(ts(2))},
				{Key: k("bare"), Cwd: ptr("/w"), LastActiveAt: ptr(ts(1))},
			},
			Turns: []model.Turn{
				{Session: k("main"), Seq: 0, Model: ptr("m1"), End: model.TurnCompleted},
				{Session: k("main"), Seq: 1, Model: ptr("m2"), End: model.TurnCompleted},
				{Session: k("child"), Seq: 0, Model: ptr("m3"), End: model.TurnCompleted},
				{Session: k("bare"), Seq: 0, End: model.TurnCompleted},
			},
		})
		ids := func(f store.SessionFilter) []string {
			t.Helper()
			got, err := ListAll(ctx, st, f)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, s := range got {
				out = append(out, s.Session.Key.NativeID)
			}
			return out
		}
		equal(t, ids(store.SessionFilter{Branch: ptr("dev")}), []string{"child"})
		equal(t, ids(store.SessionFilter{Models: []string{"m2"}}), []string{"main"})
		equal(t, ids(store.SessionFilter{Models: []string{"m3", "m1"}}), []string{"main", "child"})
		equal(t, ids(store.SessionFilter{Subagent: ptr(true)}), []string{"child"})
		equal(t, ids(store.SessionFilter{Subagent: ptr(false)}), []string{"main", "bare"})
	})

	t.Run("titles belong to their own source", func(t *testing.T) {
		st := open(t)
		b := fullBatch("s1", srcA)
		b.Titles = nil
		mustApply(t, st, stA, b)
		key := b.Sessions[0].Key
		mustApply(t, st, stB, model.Batch{Titles: []model.SessionTitle{{Session: key, Title: "From index"}}})
		title := func() *string {
			t.Helper()
			d, err := st.GetSession(ctx, key)
			if err != nil {
				t.Fatal(err)
			}
			list, _ := ListAll(ctx, st, store.SessionFilter{})
			if (d.Title == nil) != (list[0].Title == nil) || (d.Title != nil && *d.Title != *list[0].Title) {
				t.Fatalf("detail title %v and summary title %v differ", d.Title, list[0].Title)
			}
			return d.Title
		}
		equal(t, *title(), "From index")
		mustApply(t, st, stA, b)
		equal(t, *title(), "From index")
		mustApply(t, st, stB, model.Batch{Titles: []model.SessionTitle{{Session: key, Title: "Renamed"}}})
		equal(t, *title(), "Renamed")
		if err := st.ResetSource(ctx, srcB); err != nil {
			t.Fatal(err)
		}
		if got := title(); got != nil {
			t.Fatalf("title after resetting its source = %q", *got)
		}
	})

	runSearch(t, open)
	runStats(t, open)
	runReadFilters(t, open)
	runFilteredByteCap(t, open)
	runPaging(t, open)

	t.Run("turn count in summaries", func(t *testing.T) {
		st := open(t)
		b := fullBatch("s1", srcA)
		b.Turns = append(b.Turns, model.Turn{Session: b.Sessions[0].Key, Seq: 1, End: model.TurnOpen})
		mustApply(t, st, stA, b)
		got, err := ListAll(ctx, st, store.SessionFilter{})
		if err != nil {
			t.Fatal(err)
		}
		equal(t, got[0].TurnCount, 2)
	})
}

func fullBatch(id string, src model.SourceRef) model.Batch {
	key := model.SessionKey{Agent: src.Agent, NativeID: id}
	dur := 1500 * time.Millisecond
	return model.Batch{
		Sessions: []model.Session{{
			Key: key, ParentID: ptr("parent"), Cwd: ptr("/w"), Repo: ptr("git@example.com:team/project.git"),
			RepoID: ptr("example.com/team/project"), Branch: ptr("main"),
			AgentVersion: ptr("1.2.3"), StartedAt: ptr(ts(1)), LastActiveAt: ptr(ts(2)),
		}},
		Turns: []model.Turn{{
			Session: key, Seq: 0, NativeID: ptr("t0"), StartedAt: ptr(ts(1)), EndedAt: ptr(ts(2)),
			End: model.TurnCompleted, Model: ptr("m"),
		}},
		Items: []model.Item{
			{Session: key, TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: ptr("hello"), Bytes: 5, At: ptr(ts(1))},
			{Session: key, TurnSeq: 0, Seq: 1, Kind: model.ItemToolCall, Text: ptr("read a.go"), Bytes: 9, At: ptr(ts(2)),
				Call: &model.Call{NativeID: ptr("call-1"), Name: "read", Args: ptr("a.go")}},
			{Session: key, TurnSeq: 0, Seq: 2, Kind: model.ItemToolResult, Text: ptr("no such file"), Bytes: 12, At: ptr(ts(2)),
				Result: &model.Result{CallSeq: 1, OK: ptr(false), Duration: &dur}},
		},
		Usage: []model.Usage{{
			Session: key, TurnSeq: 0, Key: "m1", InputTokens: ptr(int64(3)), OutputTokens: ptr(int64(4)),
			CacheRead: ptr(int64(5)), CacheWrite: ptr(int64(6)),
		}},
		Titles: []model.SessionTitle{{Session: key, Title: "title"}},
		Attachments: []model.Attachment{
			{Session: key, TurnSeq: 0, ItemSeq: 0, Index: 0, Kind: model.AttachmentImage, MediaType: "image/png", Bytes: 4, Data: []byte{0x89, 'P', 'N', 'G'}},
			{Session: key, TurnSeq: 0, ItemSeq: 0, Index: 1, Kind: model.AttachmentFile, Name: ptr("notes.txt"), MediaType: "text/plain", Bytes: 2, Data: []byte("hi")},
			{Session: key, TurnSeq: 0, ItemSeq: 2, Index: 0, Kind: model.AttachmentDocument, Name: ptr("big.pdf"), MediaType: "application/pdf", Bytes: model.MaxAttachmentBytes + 1},
			{Session: key, TurnSeq: 0, ItemSeq: 2, Index: 1, Kind: model.AttachmentFile, Name: ptr("plan.docx"), MediaType: "application/octet-stream", Path: ptr("/Users/me/Downloads/plan.docx")},
		},
		Diagnostics: []model.Diagnostic{{Source: src, Key: "42", Message: "bad line", At: ts(1)}},
	}
}

func sparseBatch(id string, src model.SourceRef) model.Batch {
	key := model.SessionKey{Agent: src.Agent, NativeID: id}
	return model.Batch{
		Sessions: []model.Session{{Key: key, Cwd: ptr("/w")}},
		Turns:    []model.Turn{{Session: key, Seq: 0, End: model.TurnUnknown}},
		Items: []model.Item{
			{Session: key, TurnSeq: 0, Seq: 0, Kind: model.ItemReasoning, Bytes: 40},
			{Session: key, TurnSeq: 0, Seq: 1, Kind: model.ItemToolCall, Call: &model.Call{Name: "x"}},
		},
		Usage: []model.Usage{{Session: key, TurnSeq: 0, Key: "m1"}},
	}
}

func assertStored(t *testing.T, st store.Store, want model.Batch, cursor model.Cursor) {
	t.Helper()
	ctx := context.Background()
	got, err := ReadSession(ctx, st, want.Sessions[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, normTimes(got), normTimes(detailOf(want)))
	list, err := ListAll(ctx, st, store.SessionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, *list[0].Session.Cwd, *want.Sessions[0].Cwd)
	equal(t, *list[0].Title, want.Titles[0].Title)
	gs, _, err := st.SourceState(ctx, srcA)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, gs.Cursor, cursor)
}

func sameRef(a, b store.AttachmentRef) bool {
	return a.Key == b.Key && a.Kind == b.Kind && a.MediaType == b.MediaType && a.Bytes == b.Bytes && a.Stored == b.Stored &&
		(a.Name == nil) == (b.Name == nil) && (a.Name == nil || *a.Name == *b.Name) &&
		(a.Path == nil) == (b.Path == nil) && (a.Path == nil || *a.Path == *b.Path)
}

func detailOf(b model.Batch) Content {
	d := store.SessionDetail{Session: b.Sessions[0], Turns: b.Turns, Usage: b.Usage}
	if len(b.Titles) > 0 {
		d.Title = ptr(b.Titles[0].Title)
	}
	return Content{SessionDetail: d, Items: ReadView(b.Items), Attachments: b.Attachments}
}

func ReadView(items []model.Item) []model.Item {
	out := make([]model.Item, len(items))
	calls := map[[2]int]int{}
	for i, v := range items {
		out[i] = v
		if v.Call != nil {
			c := *v.Call
			out[i].Call = &c
			calls[[2]int{v.TurnSeq, v.Seq}] = i
		}
	}
	for _, v := range items {
		if v.Result == nil {
			continue
		}
		if i, ok := calls[[2]int{v.TurnSeq, v.Result.CallSeq}]; ok {
			c := out[i].Call
			c.ResultSeq, c.OK, c.Duration = &v.Seq, v.Result.OK, v.Result.Duration
		}
	}
	return out
}

func mustApply(t *testing.T, st store.Store, s store.SourceState, b model.Batch) {
	t.Helper()
	if err := st.Apply(context.Background(), s, b); err != nil {
		t.Fatal(err)
	}
}

func keys(ds []model.Diagnostic) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.Key
	}
	return out
}

func normTimes(c Content) Content {
	d := &c.SessionDetail
	u := func(p *time.Time) *time.Time {
		if p == nil {
			return nil
		}
		v := p.UTC()
		return &v
	}
	d.Session.StartedAt, d.Session.LastActiveAt = u(d.Session.StartedAt), u(d.Session.LastActiveAt)
	for i := range d.Turns {
		d.Turns[i].StartedAt, d.Turns[i].EndedAt = u(d.Turns[i].StartedAt), u(d.Turns[i].EndedAt)
	}
	for i := range c.Items {
		c.Items[i].At = u(c.Items[i].At)
	}
	return c
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}
}

func ts(sec int64) time.Time { return time.Unix(sec, 0).UTC() }

func ptr[T any](v T) *T { return &v }

func refOf(v model.Attachment) store.AttachmentRef {
	key := store.AttachmentKey{Session: v.Session, TurnSeq: v.TurnSeq, ItemSeq: v.ItemSeq, Index: v.Index}
	return store.AttachmentRef{Key: key, Kind: v.Kind, Name: v.Name, MediaType: v.MediaType, Bytes: v.Bytes, Stored: v.Data != nil, Path: v.Path}
}

type ToolCall struct {
	TurnSeq int
	ItemSeq int
	model.Call
}

func CallsOf(items []model.Item) []ToolCall {
	var out []ToolCall
	for _, v := range ReadView(items) {
		if v.Call != nil {
			out = append(out, ToolCall{TurnSeq: v.TurnSeq, ItemSeq: v.Seq, Call: *v.Call})
		}
	}
	return out
}

func (c Content) Calls() []ToolCall { return CallsOf(c.Items) }
