// asx-dev is the headless developer runner: it captures without the desktop
// app and inspects the database, so the local stack can be scripted and
// tested. Paths come from config (ASX_AGENT_HOME, ASX_DATA_DIR); the Makefile
// points them into the project's .local directory. It is not shipped.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"asx/internal/app"
	"asx/internal/capture"
	"asx/internal/config"
	"asx/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cfg, err := config.Default()
	if err != nil {
		fail(err)
	}
	fmt.Fprintf(os.Stderr, "agent home: %s\ndata dir:   %s\n", cfg.Home, cfg.DataDir)
	args := os.Args[2:]
	switch os.Args[1] {
	case "projects":
		err = runProjects(cfg, args)
	case "capture":
		err = runCapture(cfg, args)
	case "status":
		err = runStatus(cfg)
	case "sessions":
		err = runSessions(cfg, args)
	case "search":
		err = runSearch(cfg, args)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fail(err)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: asx-dev <command>
  projects [-select-all | -clear]    discover projects or explicitly select all candidates
  capture [-watch] [-timeout 10m]   capture until idle (or keep watching), then stop
  status                            sources, sessions, errors, diagnostics
  sessions [-limit 20]              most recent sessions
  search [-fields user_input,title,assistant,reasoning,tool] [-limit 20] <text>`)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "asx-dev:", err)
	os.Exit(1)
}

// runCapture runs the same Core as the desktop app. Without -watch it stops
// once the first reconcile has drained, which makes it usable in scripts.
func runCapture(cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("capture", flag.ExitOnError)
	watch := fs.Bool("watch", false, "keep capturing until interrupted")
	timeout := fs.Duration("timeout", 10*time.Minute, "give up waiting for idle after this long")
	fs.Parse(args)

	core, err := app.New(cfg)
	if err != nil {
		return err
	}
	start := time.Now()
	core.Start()
	deadline := time.After(*timeout)
	idle := false
	for !idle {
		select {
		case <-deadline:
			core.Stop()
			return fmt.Errorf("capture: not idle after %v", *timeout)
		case <-time.After(50 * time.Millisecond):
		}
		st := core.Control.Status()
		if st.State == capture.StateError {
			core.Stop()
			return errors.New("capture: engine stopped with an error (see stderr)")
		}
		idle = st.State == capture.StateIdle && st.PendingParses == 0 && st.LastReconcile != nil
	}
	fmt.Printf("captured in %v\n", time.Since(start).Round(time.Millisecond))
	if *watch {
		fmt.Println("watching; press Ctrl-C to stop")
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
	}
	st := core.Control.Status()
	if err := core.Stop(); err != nil {
		return err
	}
	for _, a := range st.Agents {
		fmt.Printf("%-10s installed=%v sources=%d errors=%d\n", a.Agent, a.Detection.Installed, a.Sources, a.Errors)
	}
	return nil
}

func runStatus(cfg config.Config) error {
	s, closeFn, err := app.OpenReadOnly(cfg)
	if err != nil {
		return err
	}
	defer closeFn()
	ctx := context.Background()
	sources, err := s.Sources(ctx)
	if err != nil {
		return err
	}
	// Cursor bytes are rewritten on every batch, so their size is the per-
	// append cost of resuming a source; it is shown to keep that visible.
	failed, cursorBytes, cursorMax := 0, 0, 0
	for _, src := range sources {
		if src.LastError != nil {
			failed++
		}
		cursorBytes += len(src.Cursor)
		cursorMax = max(cursorMax, len(src.Cursor))
	}
	sessions := 0
	for q := (store.SessionQuery{Limit: store.MaxPageSize}); ; {
		page, err := s.List(ctx, q)
		if err != nil {
			return err
		}
		sessions += len(page.Sessions)
		if q.Cursor = page.Next; q.Cursor == "" {
			break
		}
	}
	diags, err := s.Diagnostics(ctx, 0)
	if err != nil {
		return err
	}
	fmt.Printf("sources=%d with_errors=%d sessions=%d diagnostics=%d cursor_bytes=%d cursor_max=%d\n",
		len(sources), failed, sessions, len(diags), cursorBytes, cursorMax)
	return nil
}

func runSessions(cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("sessions", flag.ExitOnError)
	limit := fs.Int("limit", 20, "maximum sessions")
	fs.Parse(args)
	s, closeFn, err := app.OpenReadOnly(cfg)
	if err != nil {
		return err
	}
	defer closeFn()
	page, err := s.List(context.Background(), store.SessionQuery{Limit: *limit})
	if err != nil {
		return err
	}
	for _, v := range page.Sessions {
		title, last := "-", "-"
		if v.Title != nil {
			title = *v.Title
		}
		if v.Session.LastActiveAt != nil {
			last = v.Session.LastActiveAt.Local().Format("2006-01-02 15:04")
		}
		fmt.Printf("%s  %-8s %-40s turns=%-4d %s\n", last, v.Session.Key.Agent, v.Session.Key.NativeID, v.TurnCount, title)
	}
	return nil
}

func runSearch(cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	fields := fs.String("fields", "", "comma-separated fields (default: user_input,title,assistant)")
	limit := fs.Int("limit", 20, "maximum hits")
	fs.Parse(args)
	if fs.NArg() == 0 {
		return errors.New("search: missing text")
	}
	q := store.SearchQuery{Text: strings.Join(fs.Args(), " "), Limit: *limit}
	for _, f := range strings.Split(*fields, ",") {
		if f = strings.TrimSpace(f); f != "" {
			q.Fields = append(q.Fields, store.SearchField(f))
		}
	}
	s, closeFn, err := app.OpenReadOnly(cfg)
	if err != nil {
		return err
	}
	defer closeFn()
	page, err := s.Search(context.Background(), q)
	if err != nil {
		return err
	}
	for _, h := range page.Hits {
		pos := "title"
		if h.TurnSeq != nil {
			pos = fmt.Sprintf("turn %d item %d", *h.TurnSeq, *h.ItemSeq)
		}
		fmt.Printf("%s/%s  [%s, %s]  %s\n", h.Session.Agent, h.Session.NativeID, h.Field, pos, strings.ReplaceAll(h.Snippet, "\n", " "))
	}
	if page.Next != "" {
		fmt.Printf("(more results; raise -limit, at most %d)\n", store.MaxPageSize)
	}
	return nil
}

func runProjects(cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("projects", flag.ContinueOnError)
	all := fs.Bool("select-all", false, "explicitly select all discovered project directories")
	clear := fs.Bool("clear", false, "stop capturing all projects; keep existing history")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *all && *clear {
		return errors.New("projects: choose select-all or clear")
	}
	core, err := app.New(cfg)
	if err != nil {
		return err
	}
	defer core.Stop()
	snapshot, err := core.Desktop.Projects(context.Background())
	if err != nil {
		return err
	}
	if *all || *clear {
		paths := []string{}
		if *all {
			for _, project := range snapshot.Projects {
				if project.Available {
					paths = append(paths, project.Cwd)
				}
			}
		}
		snapshot, err = core.Desktop.SelectProjects(context.Background(), paths)
		if err != nil {
			return err
		}
	}
	for _, project := range snapshot.Projects {
		fmt.Printf("selected=%v available=%v %s\n", project.Selected, project.Available, project.Cwd)
	}
	for _, issue := range snapshot.Issues {
		fmt.Fprintf(os.Stderr, "projects: %s: %s\n", issue.Path, issue.Message)
	}
	return nil
}
