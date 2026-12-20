package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"asx/internal/service"
)

type quietShell struct{ service.Shell }

func (quietShell) Quit() {}

func TestUninstallWithDataErasesOnlyWhatAsxWroteWhileCapturing(t *testing.T) {
	for _, mine := range []string{"", "notes.txt", "snapshots/photo.txt"} {
		t.Run(mine, func(t *testing.T) {
			cfg := settings(t)
			put(t, source(cfg), fixture(t, "recent"))
			for _, name := range []string{"window.json", "machines.json", ".projects.json-1.tmp", "tailscale/state", "snapshots/owned-1/copy"} {
				content := "fake"
				if name == "machines.json" {
					content = `{"hosts":[]}`
				}
				put(t, filepath.Join(cfg.DataDir, name), []byte(content))
			}
			if mine != "" {
				put(t, filepath.Join(cfg.DataDir, mine), []byte("mine"))
			}
			c, err := New(cfg, WithoutRemote, quietShell{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := c.Stop(); err != nil {
					t.Error(err)
				}
			})
			if _, err := c.Desktop.SelectProjects(context.Background(), []string{"/"}); err != nil {
				t.Fatal(err)
			}
			c.Start()
			for _, attempt := range []string{"first", "retry"} {
				if _, err := c.Desktop.Uninstall(context.Background(), service.UninstallRequest{DeleteData: true, SkipSignOut: true}); err != nil {
					t.Fatalf("%s: %v", attempt, err)
				}
			}
			var left []string
			err = filepath.WalkDir(cfg.DataDir, func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					rel, _ := filepath.Rel(cfg.DataDir, path)
					if runtime.GOOS == "windows" && rel == lockFile {
						return nil
					}
					left = append(left, rel)
				}
				return err
			})
			if runtime.GOOS == "windows" && mine == "" {
				if err != nil || len(left) != 0 {
					t.Fatalf("data folder left with %v: %v", left, err)
				}
			} else if mine == "" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("data folder left with %v: %v", left, err)
				}
			} else if err != nil || len(left) != 1 || filepath.ToSlash(left[0]) != mine {
				t.Fatalf("left %v, want only %s: %v", left, mine, err)
			}
			if data, err := os.ReadFile(source(cfg)); err != nil || string(data) != string(fixture(t, "recent")) {
				t.Fatalf("agent session changed: %v", err)
			}
		})
	}
}
