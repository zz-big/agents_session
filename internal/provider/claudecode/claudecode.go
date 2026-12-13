package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
)

const Agent model.Agent = "claudecode"

const transcriptSource filesource.Kind = "transcript"

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	root string
}

func New(home string) *Provider {
	root := filepath.Join(home, ".claude", "projects")
	p := &Provider{root: root}
	p.Layout = filesource.Layout{
		Agent:   Agent,
		DataDir: filepath.Dir(root),
		Watch:   root,
		Roots:   []string{root},
		Descend: descendProjects,
		Match:   func(_, rel string) (filesource.Kind, bool) { _, ok := transcriptFrom(rel); return transcriptSource, ok },
		Version: firstRecordedVersion,
	}
	return p
}

func (*Provider) Info() provider.Info {
	return provider.Info{
		Agent:         Agent,
		DisplayName:   "Claude Code",
		ParserVersion: 5,
		Coverage:      coverage,
	}
}

func descendProjects(_, rel string) bool {
	parts := strings.Split(rel, string(filepath.Separator))
	return len(parts) <= 2 || (len(parts) == 3 && parts[2] == "subagents")
}

func firstRecordedVersion(ctx context.Context, refs []model.SourceRef) (*string, error) {
	for _, ref := range refs {
		version, err := recordedVersion(ctx, ref.Path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if version != "" {
			return &version, nil
		}
	}
	return nil, nil
}

const versionLines = 64

func recordedVersion(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	scan := bufio.NewScanner(io.LimitReader(f, (1<<20)+1))
	scan.Buffer(make([]byte, 4096), (1<<20)+1)
	for n := 0; n < versionLines && scan.Scan(); n++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if len(scan.Bytes()) > 1<<20 {
			return "", nil
		}
		var r struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(scan.Bytes(), &r) == nil && r.Version != "" {
			return r.Version, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := scan.Err(); err != nil && !errors.Is(err, bufio.ErrTooLong) {
		return "", err
	}
	return "", nil
}

type transcriptPath struct {
	ref    model.SourceRef
	id     string
	parent *string
}

func (p *Provider) transcript(path string) (transcriptPath, bool) {
	root, rel, ok := p.Rel(path)
	if !ok || root != p.root {
		return transcriptPath{}, false
	}
	source, ok := transcriptFrom(rel)
	if !ok {
		return transcriptPath{}, false
	}
	source.ref = model.SourceRef{Agent: Agent, Path: filepath.Join(root, rel)}
	return source, true
}

func transcriptFrom(rel string) (transcriptPath, bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	var source transcriptPath
	switch {
	case len(parts) == 2 && strings.HasSuffix(parts[1], ".jsonl") && parts[1] != ".jsonl":
		source.id = strings.TrimSuffix(parts[1], ".jsonl")
	case len(parts) == 4 && parts[2] == "subagents" && strings.HasPrefix(parts[3], "agent-") && strings.HasSuffix(parts[3], ".jsonl") && parts[3] != "agent-.jsonl":
		source.parent = pointer(parts[1])
		source.id = parts[1] + "/" + strings.TrimSuffix(parts[3], ".jsonl")
	default:
		return transcriptPath{}, false
	}
	return source, true
}
