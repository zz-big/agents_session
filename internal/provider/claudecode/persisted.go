package claudecode

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"asx/internal/model"
)

const maxPersistedOutputBytes = 4 << 20

const persistedMarker = "Full output saved to: "

func (c *checkpoint) persistedOutput(callID, preview string, b *model.Batch) string {
	if !strings.HasPrefix(strings.TrimSpace(preview), "<persisted-output>") {
		return preview
	}
	_, rest, ok := strings.Cut(preview, persistedMarker)
	if !ok {
		return preview
	}
	recorded, _, _ := strings.Cut(rest, "\n")
	recorded = strings.TrimSpace(recorded)
	key := "persisted:" + callID
	name, ok := c.toolResultName(recorded)
	if !ok {
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: key, Code: model.DiagnosticUnsupportedAttachment, Message: "saved tool output is outside the session folder; kept the preview"})
		return preview
	}
	full, err := readPersisted(filepath.Join(c.ToolResults, name))
	if err != nil {
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: key, Code: model.DiagnosticBadAttachment, Message: err.Error() + "; kept the preview"})
		return preview
	}
	return full
}

func (c *checkpoint) toolResultName(recorded string) (string, bool) {
	if !filepath.IsAbs(recorded) {
		return "", false
	}
	recorded = filepath.Clean(recorded)
	dir, name := filepath.Split(recorded)
	if name == "" || name == "." || name == ".." {
		return "", false
	}
	want := c.ToolResults
	for range 3 {
		if filepath.Base(filepath.Clean(dir)) != filepath.Base(want) {
			return "", false
		}
		dir, want = filepath.Dir(filepath.Clean(dir)), filepath.Dir(want)
	}
	return name, true
}

func readPersisted(path string) (string, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("saved tool output %s is missing", filepath.Base(path))
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPersistedOutputBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxPersistedOutputBytes {
		return "", fmt.Errorf("saved tool output %s exceeds %d bytes", filepath.Base(path), maxPersistedOutputBytes)
	}
	return string(data), nil
}
