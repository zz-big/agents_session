package claudecode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
)

const maxMetaBytes = 1 << 20

func (p *Provider) parseMeta(_ context.Context, ref model.SourceRef) (provider.ParseResult, error) {
	kind, rel, ok := p.Locate(ref)
	id, isMeta := metaFrom(rel)
	if !ok || kind != metaSource || !isMeta {
		return provider.ParseResult{}, fmt.Errorf("claudecode: invalid subagent metadata source %s: %w", ref.Path, provider.ErrBroken)
	}
	f, err := os.Open(ref.Path)
	if err != nil {
		return provider.ParseResult{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxMetaBytes+1))
	if err != nil {
		return provider.ParseResult{}, err
	}
	r := assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: id})
	var m struct {
		Description string `json:"description"`
	}
	switch {
	case len(data) > maxMetaBytes:
		r.Diagnose("meta", model.DiagnosticBadRecord, fmt.Sprintf("subagent metadata exceeds %d bytes", maxMetaBytes))
	case json.Unmarshal(data, &m) != nil:
		r.Diagnose("meta", model.DiagnosticBadRecord, "subagent metadata is not JSON")
	case strings.TrimSpace(m.Description) != "":
		r.Title(strings.TrimSpace(m.Description))
	}
	return provider.ParseResult{Batch: r.Flush()}, nil
}
