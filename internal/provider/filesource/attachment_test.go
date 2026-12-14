package filesource_test

import (
	"crypto/sha256"
	"encoding/hex"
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

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestReadAttachmentKeepsContentThatMatchesItsDigest(t *testing.T) {
	data := []byte("image bytes")
	a, err := filesource.ReadAttachment(writeFile(t, data), "", model.AttachmentImage, "", digestOf(data))
	if err != nil || string(a.Data) != string(data) || a.Bytes != int64(len(data)) || a.MediaType != "application/octet-stream" || a.Kind != model.AttachmentImage || a.Name != nil {
		t.Fatalf("attachment %+v %v", a, err)
	}
	if _, err := filesource.ReadAttachment(writeFile(t, data), "", model.AttachmentImage, "image/png", digestOf([]byte("other"))); !errors.Is(err, filesource.ErrDigestMismatch) {
		t.Errorf("mismatched digest: %v", err)
	}
	if _, err := filesource.ReadAttachment(filepath.Join(t.TempDir(), "missing"), "", model.AttachmentImage, "image/png", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
}

func TestReadAttachmentRecordsOnlyTheSizeAndNameOfOversizedFiles(t *testing.T) {
	data := make([]byte, model.MaxAttachmentBytes+1)
	a, err := filesource.ReadAttachment(writeFile(t, data), "big.png", model.AttachmentImage, "image/png", digestOf([]byte("not checked")))
	if err != nil || a.Data != nil || a.Bytes != int64(len(data)) || a.Name == nil || *a.Name != "big.png" {
		t.Fatalf("attachment bytes %d data %d %v", a.Bytes, len(a.Data), err)
	}
}

func TestIsSHA256AcceptsOnlyLowercaseHexDigests(t *testing.T) {
	good := digestOf(nil)
	for s, want := range map[string]bool{good: true, good[:63]: false, "../" + good[3:]: false, "A" + good[1:]: false} {
		if filesource.IsSHA256(s) != want {
			t.Errorf("IsSHA256(%q) != %v", s, want)
		}
	}
}
