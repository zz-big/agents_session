package filesource_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"asx/internal/model"
	"asx/internal/provider/filesource"
)

func writeFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "object")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadAttachmentKeepsContentAndDefaultsTheMediaType(t *testing.T) {
	data := []byte("image bytes")
	a, err := filesource.ReadAttachment(writeFile(t, data), "", model.AttachmentImage, "")
	if err != nil || string(a.Data) != string(data) || a.Bytes != int64(len(data)) || a.MediaType != "application/octet-stream" || a.Kind != model.AttachmentImage || a.Name != nil {
		t.Fatalf("attachment %+v %v", a, err)
	}
	if _, err := filesource.ReadAttachment(filepath.Join(t.TempDir(), "missing"), "", model.AttachmentImage, "image/png"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
}

func TestReadAttachmentRecordsOnlyTheSizeAndNameOfOversizedFiles(t *testing.T) {
	data := make([]byte, model.MaxAttachmentBytes+1)
	a, err := filesource.ReadAttachment(writeFile(t, data), "big.png", model.AttachmentImage, "image/png")
	if err != nil || a.Data != nil || a.Bytes != int64(len(data)) || a.Name == nil || *a.Name != "big.png" {
		t.Fatalf("attachment bytes %d data %d %v", a.Bytes, len(a.Data), err)
	}
}
