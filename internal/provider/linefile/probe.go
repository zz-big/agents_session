package linefile

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"asx/internal/model"
	"asx/internal/provider"
)

const (
	probeRawBytes     = (1 << 20) + 1
	probeDecodedBytes = 1 << 20
	probeRecords      = 64
)

func Identify[T any, S interface {
	*T
	State
}](ctx context.Context, ref model.SourceRef, dec Decoder, m Machine[S]) (provider.SourceProject, error) {
	s, err := m.Start(ref)
	if err != nil {
		return provider.SourceProject{}, err
	}
	err = probe(ctx, ref.Path, dec, func(offset int64, line []byte) bool {
		var discard model.Batch
		_ = m.Line(ref, s, offset, line, &discard)
		_, final := m.Identity(s)
		return final
	})
	if err != nil && !errors.Is(err, provider.ErrProjectUnknown) {
		return provider.SourceProject{}, err
	}
	session, _ := m.Identity(s)
	if p, ok := projectOf(session); ok {
		return p, nil
	}
	if err == nil {
		err = provider.ErrProjectUnknown
	}
	return provider.SourceProject{}, fmt.Errorf("%w: session has no key, cwd or parent", err)
}

func projectOf(s model.Session) (provider.SourceProject, bool) {
	p := provider.SourceProject{Session: s.Key}
	if s.Cwd != nil {
		p.Cwd = *s.Cwd
	}
	if s.ParentID != nil {
		p.ParentID = *s.ParentID
	}
	return p, p.Session.NativeID != "" && (p.Cwd != "" || p.ParentID != "")
}

func probe(ctx context.Context, path string, dec Decoder, visit func(offset int64, line []byte) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var input io.Reader = io.LimitReader(f, probeRawBytes)
	if dec != nil {
		r, closeDec, err := dec(input)
		if err != nil {
			return err
		}
		if closeDec != nil {
			defer closeDec()
		}
		input = r
	}
	return probeLines(ctx, input, visit)
}

func probeLines(ctx context.Context, r io.Reader, visit func(offset int64, line []byte) bool) error {
	input := &metadataReader{ctx: ctx, reader: io.LimitReader(r, probeDecodedBytes+1)}
	scan := bufio.NewScanner(input)
	scan.Buffer(make([]byte, 4096), probeDecodedBytes+1)
	var start, next int64
	scan.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			start, next = next, next+int64(i+1)
			return i + 1, bytes.TrimSuffix(data[:i], []byte("\r")), nil
		}
		if atEOF {
			return len(data), nil, nil
		}
		return 0, nil, nil
	})
	for n := 0; n < probeRecords && scan.Scan(); n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if input.bytes > probeDecodedBytes {
			return fmt.Errorf("%w: metadata exceeds read limit", provider.ErrProjectUnknown)
		}
		if visit(start, scan.Bytes()) {
			return nil
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := scan.Err(); err != nil {
		return fmt.Errorf("%w: metadata read: %v", provider.ErrProjectUnknown, err)
	}
	return fmt.Errorf("%w: no project in bounded metadata", provider.ErrProjectUnknown)
}

type metadataReader struct {
	ctx    context.Context
	reader io.Reader
	bytes  int
}

func (r *metadataReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(p)
	r.bytes += n
	return n, err
}
