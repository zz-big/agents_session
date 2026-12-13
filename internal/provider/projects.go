package provider

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"asx/internal/model"
)

var ErrProjectUnknown = errors.New("provider: project unknown")

type ProjectSourceKind string

const (
	ProjectSession  ProjectSourceKind = "session"
	ProjectMetadata ProjectSourceKind = "metadata"
)

type SourceProject struct {
	Kind     ProjectSourceKind
	Session  model.SessionKey
	Cwd      string
	ParentID string
}

type ProjectProvider interface {
	DescribeProject(context.Context, model.SourceRef) (SourceProject, error)
}

func ProbeMetadata(ctx context.Context, r io.Reader, visit func([]byte) (bool, error)) error {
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
			return fmt.Errorf("%w: metadata exceeds read limit", ErrProjectUnknown)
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
		return fmt.Errorf("%w: metadata read: %v", ErrProjectUnknown, err)
	}
	return fmt.Errorf("%w: no project in bounded metadata", ErrProjectUnknown)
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
