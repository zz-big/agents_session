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
	"slices"

	"asx/internal/atomicfile"
	"asx/internal/pathutil"
)

const SettingsFile = "projects.json"

func normalize(paths []string) ([]string, error) {
	unique := make(map[string]string)
	for _, path := range paths {
		if !pathutil.IsAbs(path) {
			return nil, fmt.Errorf("projects: expected an absolute directory")
		}
		if _, ok := unique[pathutil.Key(path)]; !ok {
			unique[pathutil.Key(path)] = pathutil.Clean(path)
		}
	}
	out := make([]string, 0, len(unique))
	for _, path := range unique {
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
func saveSettings(ctx context.Context, path string, paths []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		Projects []string `json:"projects"`
	}{paths})
	if err != nil {
		return fmt.Errorf("projects: encode settings: %w", err)
	}
	if err := atomicfile.Write(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("projects: save settings: %w", err)
	}
	return nil
}
