package projects

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

const SettingsFile = "projects.json"

func normalize(paths []string) ([]string, error) {
	unique := make(map[string]struct{})
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("projects: expected an absolute directory")
		}
		unique[filepath.Clean(path)] = struct{}{}
	}
	out := make([]string, 0, len(unique))
	for path := range unique {
		out = append(out, path)
	}
	slices.Sort(out)
	return out, nil
}
func loadSettings(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("projects: read settings: %w", err)
	}
	var value struct {
		Projects *[]string `json:"projects"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("projects: decode settings: %w", err)
	}
	if value.Projects == nil {
		return nil, fmt.Errorf("projects: settings must contain a projects array")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("projects: unexpected trailing settings data")
	}
	return normalize(*value.Projects)
}
func saveSettings(ctx context.Context, path string, paths []string) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		Projects []string `json:"projects"`
	}{paths})
	if err != nil {
		return fmt.Errorf("projects: encode settings: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".projects-*.tmp")
	if err != nil {
		return fmt.Errorf("projects: create settings: %w", err)
	}
	name := f.Name()
	defer func() {
		_ = f.Close()
		if err != nil {
			if removeErr := os.Remove(name); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = fmt.Errorf("%w; temporary settings cleanup: %v", err, removeErr)
			}
		}
	}()
	if _, err = f.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("projects: write settings: %w", err)
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("projects: sync settings: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("projects: close settings: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(name, path); err != nil {
		return fmt.Errorf("projects: replace settings: %w", err)
	}
	return nil
}
