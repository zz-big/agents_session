// Package linefile owns the resume mechanism shared by file-based providers:
// agent files that are append-only and newline-delimited. A Position is the
// byte offset after the last complete line plus a hash of the file's first
// PrefixBytes, so a rewritten or truncated file is detected and the provider
// resets instead of continuing from a stale offset.
//
// Files are opened with os.Open only; see AGENTS.md (agent data is read-only).
// The behavior is the provider contract in providertest.RunFile.
package linefile

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"

	"asx/internal/model"
)

// PrefixBytes is how much of the file start is hashed into a Position.
const PrefixBytes = 4096

// Position is where the next read starts. The zero value is the file start.
type Position struct {
	Offset int64
	Prefix string // hex sha256 of the first min(Offset, PrefixBytes) bytes
}

// Valid reports whether p could have been produced by Read: a non-empty
// cursor never resumes at the file start.
func (p Position) Valid() bool { return p.Offset > 0 && len(p.Prefix) == sha256.Size*2 }

// Decoder turns the raw file into the byte stream the offsets refer to, for
// example a decompressor; the returned close function may be nil. Offsets then count decoded bytes, and resuming
// replays the stream up to the offset instead of seeking.
type Decoder func(io.Reader) (io.Reader, func(), error)

// Result is the outcome of one Read.
type Result struct {
	Next  Position // equal to the input position when no complete line was read
	More  bool     // another complete line follows; read again without waiting
	Reset bool     // the file no longer extends the position; reparse from scratch
}

// Read calls fn for each complete line after pos, in order, with the line's
// own offset. A trailing line without a newline is left for a later append.
// It stops after the first line that brings the batch to maxBytes (<= 0: no
// limit), so a batch always holds at least one line. Lines may be of any
// length. fn must not retain line.
func Read(ctx context.Context, path string, pos Position, maxBytes int64, dec Decoder, fn func(offset int64, line []byte)) (Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	var input io.Reader = f
	if dec != nil {
		r, closeDec, err := dec(f)
		if err != nil {
			return Result{}, err
		}
		if closeDec != nil {
			defer closeDec()
		}
		input = r
	}
	prefix, ok, err := resume(f, input, pos, dec != nil)
	if err != nil {
		return Result{}, err // unreadable for now, not a reason to reparse
	}
	if !ok {
		return Result{Reset: true}, nil
	}
	reader := bufio.NewReaderSize(input, 64<<10)
	offset := pos.Offset
	for {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		line, err := reader.ReadBytes('\n')
		if err == io.EOF {
			break
		}
		if err != nil {
			return Result{}, err
		}
		if len(prefix) < PrefixBytes {
			prefix = append(prefix, line[:min(PrefixBytes-len(prefix), len(line))]...)
		}
		fn(offset, line)
		offset += int64(len(line))
		if maxBytes > 0 && offset-pos.Offset >= maxBytes {
			break
		}
	}
	if offset == pos.Offset {
		return Result{Next: pos}, nil
	}
	// Peek for another complete line without consuming it.
	tail, err := reader.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return Result{}, err
	}
	return Result{Next: Position{Offset: offset, Prefix: digest(prefix)}, More: len(tail) > 0 && tail[len(tail)-1] == '\n'}, nil
}

// resume verifies pos against the file and positions input at pos.Offset.
// It returns the bytes of the hashed prefix read so far.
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

// envelope guards a provider's resume state against corruption: a cursor
// whose checksum does not match is rejected, never partially trusted.
type envelope struct {
	State json.RawMessage
	Sum   string
}

// Encode wraps state in a checksummed cursor. The state type and its version
// field belong to the provider.
func Encode(state any) (model.Cursor, error) {
	data, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{State: data, Sum: digest(data)})
}

// Decode unwraps a cursor made by Encode into state. It returns false for a
// malformed or tampered cursor; the provider still validates the content.
func Decode(cur model.Cursor, state any) bool {
	var e envelope
	if json.Unmarshal(cur, &e) != nil || digest(e.State) != e.Sum {
		return false
	}
	return json.Unmarshal(e.State, state) == nil
}
