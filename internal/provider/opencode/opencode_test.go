package opencode

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/providertest"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
)

func ref(f *fixture, id string) model.SourceRef {
	return model.SourceRef{Agent: Agent, Path: f.dbPath(), Unit: id}
}

func parse(t *testing.T, p *Provider, r model.SourceRef) model.Batch {
	t.Helper()
	res, err := p.Parse(context.Background(), r, nil, provider.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if res.More || res.Reset || res.Next != nil {
		t.Fatalf("replace unit returned More=%v Reset=%v Next=%v", res.More, res.Reset, res.Next)
	}
	return res.Batch
}

func dump(t *testing.T, f *fixture) storetest.Snapshot {
	t.Helper()
	p, st := f.provider(t), testkit.TempStore(t)
	inv, err := p.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range inv.Units {
		providertest.Drain(t, p, u.Ref, st)
	}
	return storetest.Dump(t, st)
}

func TestParseBuildsTurnsFromUserAssistantAndIdleMessages(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	b := parse(t, f.provider(t), ref(f, "session-main"))
	providertest.Golden(t, "testdata/conversation.golden.json", b)

	if len(b.Turns) != 3 {
		t.Fatalf("turns %+v", b.Turns)
	}
	first, second, last := b.Turns[0], b.Turns[1], b.Turns[2]
	if first.End != model.TurnCompleted || *first.NativeID != "msg-01" || *first.Model != "model-a" || first.EndedAt == nil {
		t.Errorf("first turn %+v", first)
	}
	if second.End != model.TurnError || *second.Model != "model-b" {
		t.Errorf("a failed idle outcome ends the turn with an error: %+v", second)
	}
	if last.End != model.TurnOpen || last.EndedAt != nil {
		t.Errorf("the last turn without an idle message is open: %+v", last)
	}
	var kinds []model.ItemKind
	for _, it := range b.Items {
		if it.TurnSeq == 1 {
			kinds = append(kinds, it.Kind)
		}
	}
	want := []model.ItemKind{model.ItemUserMessage, model.ItemReasoning, model.ItemAssistantMessage, model.ItemToolCall, model.ItemToolResult, model.ItemToolCall, model.ItemToolResult, model.ItemAssistantMessage}
	if !slices.Equal(kinds, want) {
		t.Errorf("turn 1 items %v, want %v", kinds, want)
	}
	for _, it := range b.Items {
		if it.Kind == model.ItemReasoning && (it.Text != nil || it.Bytes != int64(len("c2VjcmV0"))) {
			t.Errorf("encrypted reasoning keeps only its length: %+v", it)
		}
	}
	final := map[int]storetest.ToolCall{}
	for _, c := range storetest.CallsOf(b.Items) {
		final[c.ItemSeq] = c
	}
	if c := final[3]; c.Name != "read" || *c.Args != `{"path":"/work/example/plan.md"}` || *c.ResultSeq != 4 || !*c.OK {
		t.Errorf("completed tool %+v", c)
	}
	if c := final[5]; c.OK == nil || *c.OK {
		t.Errorf("an error status is a failed tool: %+v", c)
	}
	if len(b.Usage) != 2 || b.Usage[0].Key != "msg-02" || *b.Usage[0].CacheRead != 64 || *b.Usage[1].CacheWrite != 16 {
		t.Errorf("usage %+v", b.Usage)
	}
	if len(b.Titles) != 1 || b.Titles[0].Title != "Example task" || *b.Sessions[0].Cwd != "/work/example" || *b.Sessions[0].AgentVersion != "2.3.0" {
		t.Errorf("session %+v titles %+v", b.Sessions, b.Titles)
	}
	if len(b.Diagnostics) != 0 {
		t.Errorf("diagnostics %+v", b.Diagnostics)
	}
}

func TestInlineImagesAreCopiedAndMetadataAttachmentsAreReferenced(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	b := parse(t, f.provider(t), ref(f, "session-main"))
	if len(b.Attachments) != 3 {
		t.Fatalf("attachments %+v", b.Attachments)
	}
	if r := b.Attachments[2]; r.Index != 1 || r.Kind != model.AttachmentFile || r.MediaType != "application/zip" || *r.Path != "/Users/me/Downloads/logs.zip" {
		t.Errorf("an archive is a file reference: %+v", r)
	}
	if r := b.Attachments[1]; r.TurnSeq != 2 || r.ItemSeq != 0 || r.Index != 0 || r.Kind != model.AttachmentDocument || r.Data != nil || *r.Path != "/Users/me/Downloads/notes.docx" || *r.Name != "notes.docx" || r.MediaType != "application/vnd.openxmlformats-officedocument.wordprocessingml.document" {
		t.Errorf("metadata attachment %+v", r)
	}
	a := b.Attachments[0]
	if a.TurnSeq != 1 || a.ItemSeq != 0 || a.Index != 0 || a.Kind != model.AttachmentImage || a.MediaType != "image/png" || *a.Name != "plan.png" || string(a.Data) != "\x89PNG\r\n\x1a\n" || a.Bytes != 8 {
		t.Errorf("attachment %+v", a)
	}
}

func TestFilesThatAreNotInlineImagesBecomeDiagnostics(t *testing.T) {
	f := newFixture(t)
	f.session(t, "session-files", "", "/work/example", "", 1767225600000, 1767225600000)
	f.message(t, "session-files", "msg-01", "user", 1, 1767225601000, `{"text":"look","files":[
		{"data":"iVBORw0KGgo=","mime":"image/png","source":{"type":"blob"}},
		{"data":"not base64!","mime":"image/png","source":{"type":"inline"}},
		{"data":"JVBERi0=","mime":"application/pdf","source":{"type":"inline"}},
		{"data":"iVBORw0KGgo=","mime":"image/png","source":{"type":"inline"}}],
		"metadata":{"attachments":[{"name":"bad","mime":"text/plain","path":"relative/bad.txt"},{"name":"a.txt","mime":"text/plain","path":"/work/example/a.txt"}]}}`)
	b := parse(t, f.provider(t), ref(f, "session-files"))
	got := map[string]model.DiagnosticCode{}
	for _, d := range b.Diagnostics {
		got[d.Key] = d.Code
	}
	want := map[string]model.DiagnosticCode{
		"file:msg-01/0":       model.DiagnosticUnsupportedAttachment,
		"file:msg-01/1":       model.DiagnosticBadAttachment,
		"file:msg-01/2":       model.DiagnosticUnsupportedAttachment,
		"attachment:msg-01/0": model.DiagnosticUnsupportedAttachment,
	}
	if len(got) != len(want) {
		t.Errorf("diagnostics %v, want %v", got, want)
	}
	for k, code := range want {
		if got[k] != code {
			t.Errorf("diagnostic %s = %q, want %q", k, got[k], code)
		}
	}
	if len(b.Attachments) != 2 || b.Attachments[0].Index != 0 || b.Attachments[0].Name != nil || b.Attachments[1].Index != 1 || *b.Attachments[1].Path != "/work/example/a.txt" {
		t.Errorf("the valid inline image and the absolute reference are kept, numbered from zero: %+v", b.Attachments)
	}
}

func TestChildSessionsRecordTheirParent(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	p := f.provider(t)
	b := parse(t, p, ref(f, "session-child"))
	if b.Sessions[0].ParentID == nil || *b.Sessions[0].ParentID != "session-main" || len(b.Titles) != 0 {
		t.Fatalf("child %+v titles %+v", b.Sessions, b.Titles)
	}
	project, err := p.Identify(context.Background(), ref(f, "session-child"))
	if err != nil || project.ParentID != "session-main" || project.Cwd != "/work/example" || project.Session != b.Sessions[0].Key {
		t.Fatalf("identify %+v %v", project, err)
	}
}

func TestUnknownTypesAndBadDataBecomeDiagnosticsWithoutStoppingTheSession(t *testing.T) {
	f := newFixture(t)
	f.session(t, "session-odd", "", "/work/example", "", 1767225600000, 1767225600000)
	f.message(t, "session-odd", "msg-01", "user", 1, 1767225601000, `{"text":"go"}`)
	f.message(t, "session-odd", "msg-02", "compaction", 2, 1767225602000, `{}`)
	f.message(t, "session-odd", "msg-03", "assistant", 3, 1767225603000, `{"content":[{"type":"image","url":"x"},{"type":"text","text":"done"}]}`)
	f.part(t, "session-odd", "msg-03", 0, "patch", "", 1767225603100, `{}`)
	f.part(t, "session-odd", "msg-03", 1, "tool", "call-1", 1767225603200, `{"name":"bash","state":{"status":"paused","input":{"command":"ls"}}}`)
	f.part(t, "session-odd", "msg-03", 2, "text", "", 1767225603300, `not json`)
	f.message(t, "session-odd", "msg-04", "assistant", 4, 1767225604000, `{broken`)
	f.message(t, "session-odd", "msg-05", "idle", 5, 1767225605000, `{"outcome":"cancelled"}`)
	b := parse(t, f.provider(t), ref(f, "session-odd"))
	got := map[string]model.DiagnosticCode{}
	for _, d := range b.Diagnostics {
		if d.Source != ref(f, "session-odd") {
			t.Errorf("diagnostic source %+v", d.Source)
		}
		got[d.Key] = d.Code
	}
	want := map[string]model.DiagnosticCode{
		"kind:message/compaction": model.DiagnosticUnknownRecord,
		"kind:content/image":      model.DiagnosticUnknownRecord,
		"kind:part/patch":         model.DiagnosticUnknownRecord,
		"kind:tool_status/paused": model.DiagnosticUnknownRecord,
		"kind:outcome/cancelled":  model.DiagnosticUnknownRecord,
		"part:msg-03/2":           model.DiagnosticBadRecord,
		"message:msg-04":          model.DiagnosticBadRecord,
	}
	if len(got) != len(want) {
		t.Errorf("diagnostics %v, want %v", got, want)
	}
	for k, code := range want {
		if got[k] != code {
			t.Errorf("diagnostic %s = %q, want %q", k, got[k], code)
		}
	}
	if len(b.Turns) != 1 || b.Turns[0].End != model.TurnUnknown || b.Turns[0].EndedAt == nil {
		t.Errorf("an unknown outcome ends the turn as unknown: %+v", b.Turns)
	}
	for _, c := range storetest.CallsOf(b.Items) {
		if c.ResultSeq != nil || c.OK != nil {
			t.Errorf("a tool in an unknown state has no result: %+v", c)
		}
	}
}

func TestInventoryRouteAndStatAgreeAndFingerprintsFollowInPlaceUpdates(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	p := f.provider(t)
	inv, err := p.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Watch) != 1 || inv.Watch[0] != filepath.Dir(f.dbPath()) {
		t.Fatalf("watch %v", inv.Watch)
	}
	var ids []string
	for _, u := range inv.Units {
		ids = append(ids, u.Ref.Unit)
		if u.Mode != provider.Replace {
			t.Errorf("%s mode %d", u.Ref.Unit, u.Mode)
		}
		got, err := p.Stat(context.Background(), u.Ref)
		if err != nil || got != u {
			t.Errorf("Stat(%s) = %+v, %v; inventory %+v", u.Ref.Unit, got, err, u)
		}
	}
	if !slices.Equal(ids, []string{"session-child", "session-main"}) {
		t.Fatalf("units %v", ids)
	}
	for _, path := range []string{f.dbPath(), f.dbPath() + "-wal"} {
		if r := p.Route(path); !r.Rescan || len(r.Refs) != 0 {
			t.Errorf("Route(%s) = %+v", path, r)
		}
	}
	for _, path := range []string{f.dbPath() + "-shm", filepath.Join(filepath.Dir(f.dbPath()), "log", "x.log")} {
		if r := p.Route(path); r.Rescan || len(r.Refs) != 0 {
			t.Errorf("Route(%s) = %+v", path, r)
		}
	}
	before := inv.Units[1]
	f.exec(t, `UPDATE session_part SET data = json_set(data, '$.text', 'Reading it again.'), time_updated = time_updated + 1 WHERE message_id = 'msg-05' AND ordinal = 1`)
	after, err := p.Stat(context.Background(), before.Ref)
	if err != nil || after.Fingerprint == before.Fingerprint {
		t.Fatalf("an updated part keeps fingerprint %s: %v", after.Fingerprint, err)
	}
	f.exec(t, `DELETE FROM session_part WHERE message_id = 'msg-05' AND ordinal = 3`)
	deleted, err := p.Stat(context.Background(), before.Ref)
	if err != nil || deleted.Fingerprint == after.Fingerprint {
		t.Fatalf("a deleted part keeps fingerprint %s: %v", deleted.Fingerprint, err)
	}
}

func TestDeletedSessionsAreNotExist(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	p := f.provider(t)
	f.exec(t, `DELETE FROM session_message WHERE session_id = 'session-child'`)
	f.exec(t, `DELETE FROM session_v2 WHERE id = 'session-child'`)
	r := ref(f, "session-child")
	if _, err := p.Stat(context.Background(), r); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat error %v", err)
	}
	if _, err := p.Parse(context.Background(), r, nil, provider.Limits{}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Parse error %v", err)
	}
	if _, err := p.Identify(context.Background(), r); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Identify error %v", err)
	}
}

func TestRowsStillOnlyInTheWriteAheadLogAreRead(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	if info, err := os.Stat(f.dbPath() + "-wal"); err != nil || info.Size() == 0 {
		t.Fatalf("fixture has no write-ahead log: %v %v", info, err)
	}
	b := parse(t, f.provider(t), ref(f, "session-main"))
	if len(b.Items) == 0 {
		t.Fatal("rows in the write-ahead log were not read")
	}
}

func TestAgentDataIsOnlyRead(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	dir := filepath.Dir(f.dbPath())
	stamp := func() map[string]time.Time {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]time.Time{}
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = info.ModTime()
		}
		return out
	}
	before := stamp()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	snap := dump(t, f)
	if len(snap.Sessions) != 2 {
		t.Fatalf("sessions %d", len(snap.Sessions))
	}
	after := stamp()
	if len(after) != len(before) {
		t.Fatalf("agent directory changed: %v -> %v", before, after)
	}
	for name, at := range before {
		if !after[name].Equal(at) {
			t.Errorf("%s modified", name)
		}
	}
}

func TestSnapshotsMatchTheCoverageDeclaration(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	produced := providertest.Produced(dump(t, f))
	cov := f.provider(t).Info().Coverage
	for _, field := range provider.Fields {
		s, ok := cov[field]
		if !ok {
			t.Errorf("%s is not declared", field)
		}
		if (s == provider.Captured) != produced[field] {
			t.Errorf("%s declared %d, produced %v", field, s, produced[field])
		}
	}
}

func TestSnapshotsKeepStoreInvariants(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	for _, c := range dump(t, f).Sessions {
		s := c.Session
		if s.RepoID != nil || (s.StartedAt != nil && s.LastActiveAt != nil && s.LastActiveAt.Before(*s.StartedAt)) {
			t.Errorf("session %+v", s)
		}
		kinds := map[[2]int]model.ItemKind{}
		for _, it := range c.Items {
			kinds[[2]int{it.TurnSeq, it.Seq}] = it.Kind
			if it.Text != nil && int64(len(*it.Text)) > it.Bytes {
				t.Errorf("item %d/%d longer than its bytes", it.TurnSeq, it.Seq)
			}
		}
		for _, call := range c.Calls() {
			if call.Name == "" || (call.ResultSeq != nil && kinds[[2]int{call.TurnSeq, *call.ResultSeq}] != model.ItemToolResult) {
				t.Errorf("tool call %+v", call)
			}
		}
	}
}

func TestWithoutAnInstallTheInventoryIsEmptyAndWithoutSnapshotsReadsFail(t *testing.T) {
	home := t.TempDir()
	p := New(home, nil)
	d, err := p.Detect(context.Background())
	if err != nil || d.Installed {
		t.Fatalf("detect %+v %v", d, err)
	}
	inv, err := p.Inventory(context.Background())
	if err != nil || len(inv.Units) != 0 || len(inv.Watch) != 0 {
		t.Fatalf("inventory %+v %v", inv, err)
	}
	f := newFixture(t)
	f.conversation(t)
	if _, err := New(f.home, nil).Inventory(context.Background()); !errors.Is(err, errNoSnapshots) {
		t.Fatalf("inventory without snapshots: %v", err)
	}
}

func TestLastActivityIsTheLastConversationWriteNotASessionSettingChange(t *testing.T) {
	f := newFixture(t)
	f.conversation(t)
	f.exec(t, `UPDATE session_v2 SET time_updated = 1767312000000 WHERE id = 'session-main'`)
	p := f.provider(t)
	res, err := p.Parse(context.Background(), ref(f, "session-main"), nil, provider.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	got := res.Batch.Sessions[0].LastActiveAt
	if want := time.UnixMilli(1767225620000).UTC(); got == nil || !got.Equal(want) {
		t.Fatalf("LastActiveAt = %v, want the last message at %v", got, want)
	}
	f.exec(t, `UPDATE session_part SET time_updated = 1767225699000 WHERE message_id = 'msg-05' AND ordinal = 1`)
	res, err = p.Parse(context.Background(), ref(f, "session-main"), nil, provider.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := res.Batch.Sessions[0].LastActiveAt, time.UnixMilli(1767225699000).UTC(); got == nil || !got.Equal(want) {
		t.Fatalf("LastActiveAt = %v, want the rewritten part at %v", got, want)
	}
}
