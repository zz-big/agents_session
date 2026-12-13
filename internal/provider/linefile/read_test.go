package linefile_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/provider/linefile"
)

type line struct {
	offset int64
	text   string
}

func read(t *testing.T, path string, pos linefile.Position, max int64, dec linefile.Decoder) ([]line, linefile.Result) {
	t.Helper()
	var got []line
	res, err := linefile.Read(context.Background(), path, pos, max, dec, func(offset int64, l []byte) {
		got = append(got, line{offset, string(l)})
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, res
}

func file(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.jsonl")
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendTo(t *testing.T, path, data string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(data); err != nil {
		t.Fatal(err)
	}
}

func TestPartialLineWaitsForAppend(t *testing.T) {
	path := file(t, "a\nb")
	got, res := read(t, path, linefile.Position{}, 0, nil)
	if len(got) != 1 || got[0] != (line{0, "a\n"}) || res.Next.Offset != 2 || res.More || res.Reset {
		t.Fatalf("first %+v %+v", got, res)
	}
	same, again := read(t, path, res.Next, 0, nil)
	if len(same) != 0 || again.Next != res.Next {
		t.Fatalf("no progress expected %+v %+v", same, again)
	}
	appendTo(t, path, "c\n")
	got, res = read(t, path, res.Next, 0, nil)
	if len(got) != 1 || got[0] != (line{2, "bc\n"}) || res.Next.Offset != 5 {
		t.Fatalf("after append %+v %+v", got, res)
	}
}

func TestBatchLimitKeepsAtLeastOneLine(t *testing.T) {
	path := file(t, "aaaa\nb\nc\n")
	got, res := read(t, path, linefile.Position{}, 1, nil)
	if len(got) != 1 || !res.More {
		t.Fatalf("first %+v %+v", got, res)
	}
	got, res = read(t, path, res.Next, 3, nil)
	if len(got) != 2 || got[1] != (line{7, "c\n"}) || res.More {
		t.Fatalf("rest %+v %+v", got, res)
	}
}

func TestRewriteAndTruncationReset(t *testing.T) {
	path := file(t, "a\nb\n")
	_, res := read(t, path, linefile.Position{}, 0, nil)
	if err := os.WriteFile(path, []byte("x\ny\nz\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, r := read(t, path, res.Next, 0, nil); !r.Reset {
		t.Fatal("rewritten prefix not detected")
	}
	long := strings.Repeat("x", linefile.PrefixBytes) + "\n" + "tail\n"
	path = file(t, long)
	_, res = read(t, path, linefile.Position{}, 0, nil)
	if err := os.WriteFile(path, []byte(long[:linefile.PrefixBytes+1]), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, r := read(t, path, res.Next, 0, nil); !r.Reset {
		t.Fatal("truncation not detected")
	}
}

func TestLongLine(t *testing.T) {
	big := strings.Repeat("x", 3<<20) + "\n"
	got, res := read(t, file(t, big+"y\n"), linefile.Position{}, 1, nil)
	if len(got) != 1 || len(got[0].text) != len(big) || !res.More {
		t.Fatalf("long line %d %+v", len(got), res)
	}
}

func TestDecodedOffsets(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte(strings.Repeat("x", linefile.PrefixBytes) + "\nsecond\nthird\n"))
	zw.Close()
	path := file(t, buf.String())
	dec := func(r io.Reader) (io.Reader, func(), error) {
		z, err := gzip.NewReader(r)
		if err != nil {
			return nil, nil, err
		}
		return z, func() { z.Close() }, nil
	}
	_, res := read(t, path, linefile.Position{}, 1, dec)
	got, res := read(t, path, res.Next, 0, dec)
	if len(got) != 2 || got[0] != (line{linefile.PrefixBytes + 1, "second\n"}) || res.More {
		t.Fatalf("decoded %+v %+v", got, res)
	}
}

func TestCursorEnvelope(t *testing.T) {
	type state struct{ N int }
	cur, err := linefile.Encode(state{7})
	if err != nil {
		t.Fatal(err)
	}
	var got state
	if !linefile.Decode(cur, &got) || got.N != 7 {
		t.Fatalf("round trip %+v", got)
	}
	tampered := bytes.Replace(cur, []byte("7"), []byte("8"), 1)
	if linefile.Decode(tampered, &got) || linefile.Decode([]byte("{"), &got) {
		t.Fatal("tampered cursor accepted")
	}
}

func TestReadErrorIsNotReset(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	for i := range 2000 {
		fmt.Fprintf(zw, "line %d\n", i*7919)
	}
	zw.Close()
	path := file(t, buf.String())
	dec := func(r io.Reader) (io.Reader, func(), error) {
		z, err := gzip.NewReader(r)
		return z, nil, err
	}
	_, res := read(t, path, linefile.Position{}, 0, dec)
	data := buf.Bytes()
	for i := 20; i < len(data)-20; i++ {
		data[i] ^= 0xff
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := linefile.Read(context.Background(), path, res.Next, 0, dec, func(int64, []byte) {})
	if err == nil || got.Reset {
		t.Fatalf("corrupt stream: %+v %v", got, err)
	}
}

func TestLineAtReturnsTheCompleteLineAtADecodedOffset(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte("first\nsecond\npartial"))
	zw.Close()
	path := file(t, buf.String())
	dec := func(r io.Reader) (io.Reader, func(), error) {
		z, err := gzip.NewReader(r)
		if err != nil {
			return nil, nil, err
		}
		return z, func() { z.Close() }, nil
	}
	if got, err := linefile.LineAt(path, dec, 6); err != nil || string(got) != "second\n" {
		t.Fatalf("line %q %v", got, err)
	}
	if _, err := linefile.LineAt(path, dec, 13); err == nil {
		t.Fatal("incomplete last line must not be returned")
	}
	if _, err := linefile.LineAt(path, dec, 99); err == nil {
		t.Fatal("offset past the end must fail")
	}
}
