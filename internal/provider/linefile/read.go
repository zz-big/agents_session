package linefile

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"

	"github.com/klauspost/compress/zstd"
)

const PrefixBytes = 4096

type Position struct {
	Offset int64
	Prefix string
}

func (p Position) Valid() bool { return p.Offset > 0 && len(p.Prefix) == sha256.Size*2 }

type Decoder func(io.Reader) (io.Reader, func(), error)

func decoded(r io.Reader, dec Decoder) (io.Reader, func(), error) {
	done := func() {}
	if dec == nil {
		return r, done, nil
	}
	out, closeDec, err := dec(r)
	if closeDec != nil {
		done = closeDec
	}
	return out, done, err
}

type Result struct {
	Next  Position
	More  bool
	Reset bool
}

func Read(ctx context.Context, path string, pos Position, maxBytes int64, dec Decoder, fn func(offset int64, line []byte)) (Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	input, closeInput, err := decoded(f, dec)
	if err != nil {
		return Result{}, err
	}
	defer closeInput()
	prefix, ok, err := resume(f, input, pos, dec != nil)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{Reset: true}, nil
	}
	reader := bufio.NewReaderSize(input, 64<<10)
	offset, err := scan(ctx, reader, pos.Offset, func(offset int64, line []byte) bool {
		if len(prefix) < PrefixBytes {
			prefix = append(prefix, line[:min(PrefixBytes-len(prefix), len(line))]...)
		}
		fn(offset, line)
		next := offset + int64(len(line))
		return maxBytes <= 0 || next-pos.Offset < maxBytes
	})
	if err != nil {
		return Result{}, err
	}
	if offset == pos.Offset {
		return Result{Next: pos}, nil
	}
	tail, err := reader.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return Result{}, err
	}
	return Result{Next: Position{Offset: offset, Prefix: digest(prefix)}, More: len(tail) > 0 && tail[len(tail)-1] == '\n'}, nil
}

func scan(ctx context.Context, r *bufio.Reader, offset int64, visit func(offset int64, line []byte) bool) (int64, error) {
	for {
		if err := ctx.Err(); err != nil {
			return offset, err
		}
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			return offset, nil
		}
		if err != nil {
			return offset, err
		}
		next := offset + int64(len(line))
		if !visit(offset, line) {
			return next, nil
		}
		offset = next
	}
}

const (
	headBytes   = 1 << 20
	headRecords = 64
)

func Head(ctx context.Context, path string, dec Decoder, visit func(offset int64, line []byte) bool) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	raw := &io.LimitedReader{R: f, N: headBytes + 1}
	input, closeInput, err := decoded(raw, dec)
	if err != nil {
		return false, err
	}
	defer closeInput()
	stopped, records := false, 0
	_, err = scan(ctx, bufio.NewReader(io.LimitReader(input, headBytes)), 0, func(offset int64, line []byte) bool {
		records++
		stopped = visit(offset, line)
		return !stopped && records < headRecords
	})
	if err != nil && ctx.Err() == nil && raw.N == 0 {
		return false, nil
	}
	return stopped, err
}

func resume(f *os.File, input io.Reader, pos Position, decoded bool) ([]byte, bool, error) {
	prefix := make([]byte, min(pos.Offset, PrefixBytes))
	if _, err := io.ReadFull(input, prefix); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, false, nil
		}
		return nil, false, err
	}
	if pos.Offset > 0 && digest(prefix) != pos.Prefix {
		return nil, false, nil
	}
	skip := pos.Offset - int64(len(prefix))
	if skip <= 0 {
		return prefix, true, nil
	}
	if decoded {
		if _, err := io.CopyN(io.Discard, input, skip); err != nil {
			if err == io.EOF {
				return nil, false, nil
			}
			return nil, false, err
		}
		return prefix, true, nil
	}
	fi, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if fi.Size() < pos.Offset {
		return nil, false, nil
	}
	_, err = f.Seek(pos.Offset, io.SeekStart)
	return prefix, err == nil, err
}

func digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func Zstd(r io.Reader) (io.Reader, func(), error) {
	d, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(128<<20))
	if err != nil {
		return nil, nil, err
	}
	return d, d.Close, nil
}

func lineAt(path string, dec Decoder, offset int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var input io.Reader = f
	if dec != nil {
		var closeInput func()
		input, closeInput, err = decoded(f, dec)
		if err != nil {
			return nil, err
		}
		defer closeInput()
		if _, err := io.CopyN(io.Discard, input, offset); err != nil {
			return nil, fmt.Errorf("linefile: line at %d of %s: %w", offset, path, err)
		}
	} else if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("linefile: line at %d of %s: %w", offset, path, err)
	}
	line, err := bufio.NewReader(input).ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("linefile: line at %d of %s: %w", offset, path, err)
	}
	return line, nil
}
