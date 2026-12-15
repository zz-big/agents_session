package antigravity_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/antigravity"
	"asx/internal/provider/providertest"
	"asx/internal/testkit"
)

const (
	desktop = ".gemini/antigravity/"
	cli     = ".gemini/antigravity-cli/"
	example = `["file:///work/example"]`

	summariesName = "conversation_summaries.db"
)

func transcript(app, id string) string {
	return app + "brain/" + id + "/.system_generated/logs/transcript_full.jsonl"
}

type row struct{ id, title, workspaces, parent, app string }

func summaries(t testing.TB, rows ...row) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "summaries.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, title text NOT NULL DEFAULT "", workspace_uris text NOT NULL, parent_conversation_id text NOT NULL DEFAULT "", app_data_dir text NOT NULL DEFAULT "")`); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES (?, ?, ?, ?, ?)`, r.id, r.title, r.workspaces, r.parent, r.app); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func factory(t testing.TB) func(home string) provider.Provider {
	desktopRows := summaries(t,
		row{"session-main", "Read the notes", `["vscode-remote://host/work","file:///work/my%20example"]`, "", "antigravity"},
		row{"session-child", "", "", "session-main", ""},
		row{"session-cli", "Stale title", "[]", "", "antigravity-cli"},
		row{"session-future", "", example, "", "antigravity"},
		row{"session-malformed", "", example, "", "antigravity"},
		row{"session-image", "", example, "", "antigravity"})
	cliRows := summaries(t, row{"session-cli", "Greeting", example, "", "antigravity-cli"})
	return func(home string) provider.Provider {
		put(t, filepath.Join(home, desktop, summariesName), desktopRows)
		put(t, filepath.Join(home, cli, summariesName), cliRows)
		return antigravity.New(home, testkit.Snapshots{T: t})
	}
}

func put(t testing.TB, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func single(t testing.TB, name string) providertest.FileCase {
	return providertest.FileCase{Name: name, Files: map[string]string{transcript(desktop, "session-"+name): providertest.Fixture(t, name)}}
}

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: map[string]string{
			transcript(desktop, "session-main"):  providertest.Fixture(t, "main"),
			transcript(desktop, "session-child"): providertest.Fixture(t, "child"),
			transcript(cli, "session-cli"):       providertest.Fixture(t, "cli"),
		}},
		single(t, "future"),
		single(t, "malformed"),
	}
}

func imageCase(t testing.TB) providertest.FileCase {
	c := single(t, "image")
	c.Files[desktop+"brain/session-image/.user_uploaded/media_1.png"] = "\x89PNG\r\n\x1a\n"
	return c
}

func TestSuite(t *testing.T) {
	all := append(cases(t), imageCase(t))
	providertest.Suite{New: factory(t), Contract: cases(t), Golden: all, Coverage: all, Unknown: []string{"BROWSER_STEP"}}.Run(t)
}

func TestSummaryChangesReidentifyAndReparseTheSession(t *testing.T) {
	home := t.TempDir()
	path, db := filepath.Join(home, transcript(desktop, "session-main")), filepath.Join(home, desktop, summariesName)
	put(t, path, providertest.Fixture(t, "main"))
	p := antigravity.New(home, testkit.Snapshots{T: t})
	ctx, ref := context.Background(), model.SourceRef{Agent: antigravity.Agent, Path: path}
	if _, err := p.Identify(ctx, ref); !errors.Is(err, provider.ErrProjectUnknown) {
		t.Fatalf("Identify without a summary: %v", err)
	}
	var cursor model.Cursor
	seen := map[model.Fingerprint]bool{}
	for _, r := range []row{
		{"session-main", "", example, "", "antigravity"},
		{"session-main", "A title", example, "", "antigravity"},
		{"session-main", "A title", `["file:///work/other"]`, "", "antigravity"},
	} {
		put(t, db, summaries(t, r))
		if route := p.Route(db + "-wal"); len(route.Refs) != 1 || route.Refs[0] != ref {
			t.Fatalf("Route of the summary log: %+v", route)
		}
		u, err := p.Stat(ctx, ref)
		if err != nil || seen[u.Fingerprint] {
			t.Fatalf("Stat after %+v: %+v, %v", r, u, err)
		}
		seen[u.Fingerprint] = true
		if cursor != nil {
			if res, err := p.Parse(ctx, ref, cursor, provider.Limits{}); err != nil || !res.Reset {
				t.Fatalf("Parse after %+v: %+v, %v", r, res, err)
			}
		}
		res, err := p.Parse(ctx, ref, nil, provider.Limits{})
		if err != nil || (r.title != "") != (len(res.Batch.Titles) == 1) {
			t.Fatalf("titles after %+v: %+v, %v", r, res.Batch.Titles, err)
		}
		cursor = res.Next
	}
}

func TestAnUnreadableSummaryDatabaseAffectsOnlyItsOwnApp(t *testing.T) {
	home := t.TempDir()
	put(t, filepath.Join(home, transcript(desktop, "session-main")), providertest.Fixture(t, "main"))
	put(t, filepath.Join(home, transcript(cli, "session-cli")), providertest.Fixture(t, "cli"))
	put(t, filepath.Join(home, desktop, summariesName), summaries(t, row{"session-main", "", example, "", "antigravity"}))
	put(t, filepath.Join(home, cli, summariesName), "not a database")
	p, ctx := antigravity.New(home, testkit.Snapshots{T: t}), context.Background()
	inv, err := p.Inventory(ctx)
	if err != nil || len(inv.Units) != 2 || len(inv.Watch) != 2 {
		t.Fatalf("Inventory: %+v, %v", inv, err)
	}
	for _, u := range inv.Units {
		_, err := p.Identify(ctx, u.Ref)
		if broken := strings.Contains(u.Ref.Path, "antigravity-cli"); (err != nil) != broken || errors.Is(err, provider.ErrProjectUnknown) {
			t.Fatalf("Identify %s: %v", u.Ref.Path, err)
		}
	}
}
