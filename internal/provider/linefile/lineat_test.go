package linefile

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestLineAtReturnsTheCompleteLineAtADecodedOffset(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte("first\nsecond\npartial"))
	zw.Close()
	path := filepath.Join(t.TempDir(), "a.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	dec := func(r io.Reader) (io.Reader, func(), error) {
		z, err := gzip.NewReader(r)
		if err != nil {
			return nil, nil, err
		}
		return z, func() { z.Close() }, nil
	}
	if got, err := lineAt(path, dec, 6); err != nil || string(got) != "second\n" {
		t.Fatalf("line %q %v", got, err)
	}
	if _, err := lineAt(path, dec, 13); err == nil {
		t.Fatal("incomplete last line must not be returned")
	}
	if _, err := lineAt(path, dec, 99); err == nil {
		t.Fatal("offset past the end must fail")
	}
}
