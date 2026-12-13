package linefile

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"

	"asx/internal/provider"
)

const probeRawBytes = (1 << 20) + 1

func Probe(ctx context.Context, path string, dec Decoder, visit func(line []byte) (bool, error)) error {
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
	return probeMetadata(ctx, input, visit)
}

func probeMetadata(ctx context.Context, r io.Reader, visit func([]byte) (bool, error)) error {
	input := &metadataReader{ctx: ctx, reader: io.LimitReader(r, (1<<20)+1)}
	scan := bufio.NewScanner(input)
	scan.Buffer(make([]byte, 4096), (1<<20)+1)
	scan.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			return i + 1, bytes.TrimSuffix(data[:i], []byte("\r")), nil
		}
		if atEOF {
			return len(data), nil, nil
		}
		return 0, nil, nil
	})
	for n := 0; n < 64 && scan.Scan(); n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if input.bytes > 1<<20 {
			return fmt.Errorf("%w: metadata exceeds read limit", provider.ErrProjectUnknown)
		}
		found, err := visit(scan.Bytes())
		if err != nil {
			return err
		}
		if found {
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
