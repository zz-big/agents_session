package opencode

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

const schema = `
CREATE TABLE session_v2 (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, parent_id TEXT, directory TEXT NOT NULL, title TEXT, version TEXT NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL);
CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal));
CREATE TABLE credential (id TEXT PRIMARY KEY, secret TEXT);
`

type fixture struct {
	home string
	db   *sql.DB
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".local", "share", "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "opencode.db")+"?_pragma=journal_mode(wal)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	f := &fixture{home: home, db: db}
	f.exec(t, schema)
	return f
}

func (f *fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) session(t *testing.T, id, parent, directory, title string, created, updated int64) {
	t.Helper()
	f.exec(t, `INSERT INTO session_v2 VALUES (?, 'project-a', NULLIF(?, ''), ?, NULLIF(?, ''), '2.3.0', ?, ?)`, id, parent, directory, title, created, updated)
}

func (f *fixture) message(t *testing.T, session, id, kind string, seq int, at int64, data string) {
	t.Helper()
	f.exec(t, `INSERT INTO session_message VALUES (?, ?, ?, ?, ?, ?, ?)`, id, session, kind, seq, at, at, data)
}

func (f *fixture) part(t *testing.T, session, message string, ordinal int, kind, call string, at int64, data string) {
	t.Helper()
	f.exec(t, `INSERT INTO session_part VALUES (?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)`, message, session, ordinal, kind, call, at, at, data)
}

func (f *fixture) dbPath() string {
	return filepath.Join(f.home, ".local", "share", "opencode", "opencode.db")
}

func (f *fixture) provider(t *testing.T) *Provider {
	return New(f.home, copies{t})
}

func (f *fixture) conversation(t *testing.T) {
	t.Helper()
	f.session(t, "session-main", "", "/work/example", "Example task", 1767225600000, 1767225660000)
	f.message(t, "session-main", "msg-00", "system", 0, 1767225600500, `{"text":"injected instructions","description":"Instructions","metadata":{"notice":"instructions","instructionSources":["AGENTS.md"]},"time":{"created":1767225600500}}`)
	f.message(t, "session-main", "msg-01", "user", 1, 1767225601000, `{"text":"list the files","files":[],"time":{"created":1767225601000}}`)
	f.message(t, "session-main", "msg-02", "assistant", 2, 1767225602000, `{"agent":"build","content":[{"type":"text","text":"Here they are."}],"model":{"id":"model-a","providerID":"example"},"finish":"stop","tokens":{"input":120,"output":30,"reasoning":0,"cache":{"read":64,"write":0}},"time":{"created":1767225602000,"completed":1767225603000}}`)
	f.message(t, "session-main", "msg-03", "idle", 3, 1767225604000, `{"outcome":"succeeded","time":{"created":1767225604000}}`)
	f.message(t, "session-main", "msg-04", "user", 4, 1767225610000, `{"text":"read the plan","files":[{"data":"iVBORw0KGgo=","mime":"image/png","source":{"type":"inline"},"name":"plan.png"}],"time":{"created":1767225610000}}`)
	f.message(t, "session-main", "msg-05", "assistant", 5, 1767225611000, `{"agent":"build","content":[],"model":{"id":"model-b","providerID":"example"},"finish":"tool-calls","tokens":{"input":200,"output":40,"reasoning":12,"cache":{"read":0,"write":16}},"time":{"created":1767225611000}}`)
	f.part(t, "session-main", "msg-05", 0, "reasoning", "", 1767225611100, `{"type":"reasoning","text":"","native":{"itemId":"item-1","reasoningEncryptedContent":"c2VjcmV0"},"time":{"created":1767225611100,"completed":1767225611200}}`)
	f.part(t, "session-main", "msg-05", 1, "text", "", 1767225611300, `{"type":"text","text":"Reading it now.","native":{"itemId":"item-2"}}`)
	f.part(t, "session-main", "msg-05", 2, "tool", "call-1", 1767225611400, `{"type":"tool","id":"call-1","name":"read","executed":false,"state":{"status":"completed","input":{"path":"/work/example/plan.md"},"content":[{"type":"text","text":"# Plan"}],"metadata":{"truncated":false}},"time":{"created":1767225611400,"ran":1767225611450,"completed":1767225611500}}`)
	f.part(t, "session-main", "msg-05", 3, "tool", "call-2", 1767225611600, `{"type":"tool","id":"call-2","name":"read","state":{"status":"error","input":{"path":"/work/example/missing.md"},"content":[{"type":"text","text":"not found"}]},"time":{"created":1767225611600}}`)
	f.message(t, "session-main", "msg-06", "assistant", 6, 1767225612000, `{"agent":"build","content":[{"type":"text","text":"The plan has one heading."}],"model":{"id":"model-b","providerID":"example"},"finish":"error","time":{"created":1767225612000}}`)
	f.message(t, "session-main", "msg-07", "idle", 7, 1767225613000, `{"outcome":"failed","error":{"type":"provider.invalid-request","message":"bad request"},"time":{"created":1767225613000}}`)
	f.message(t, "session-main", "msg-08", "user", 8, 1767225620000, `{"text":"summarize the notes\nAttached file: `+"`/Users/me/Downloads/notes.docx`"+`","files":[],"metadata":{"attachments":[{"name":"notes.docx","mime":"application/octet-stream","path":"/Users/me/Downloads/notes.docx"},{"name":"logs.zip","mime":"application/zip","path":"/Users/me/Downloads/logs.zip"}]},"time":{"created":1767225620000}}`)
	f.session(t, "session-child", "session-main", "/work/example", "", 1767225630000, 1767225640000)
	f.message(t, "session-child", "msg-11", "user", 1, 1767225631000, `{"text":"subtask","files":[{"uri":"media:0000000000000000000000000000000000000000000000000000000000000000","mime":"image/png","source":{"type":"inline"},"name":"stored.png"}],"time":{"created":1767225631000}}`)
	f.message(t, "session-child", "msg-12", "assistant", 2, 1767225632000, `{"agent":"build","content":[],"model":{"id":"model-a","providerID":"example"},"time":{"created":1767225632000}}`)
	f.part(t, "session-child", "msg-12", 0, "tool", "call-3", 1767225632100, `{"type":"tool","id":"call-3","name":"read","state":{"status":"streaming","input":"{\"path\":"},"time":{"created":1767225632100}}`)
	f.message(t, "session-child", "msg-13", "idle", 3, 1767225633000, `{"outcome":"interrupted","time":{"created":1767225633000}}`)
}

type copies struct{ t *testing.T }

func (c copies) Acquire(ctx context.Context, sources []string) ([]string, func(), error) {
	dir := c.t.TempDir()
	out := make([]string, len(sources))
	for i, src := range sources {
		in, err := os.Open(src)
		if errors.Is(err, fs.ErrNotExist) && i > 0 {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		dst := filepath.Join(dir, filepath.Base(src))
		w, err := os.Create(dst)
		if err != nil {
			in.Close()
			return nil, nil, err
		}
		_, err = io.Copy(w, in)
		in.Close()
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, nil, err
		}
		out[i] = dst
	}
	return out, func() {}, nil
}
