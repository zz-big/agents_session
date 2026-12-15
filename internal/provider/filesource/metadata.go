package filesource

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
)

const maxMetadataBytes = 1 << 20

func ParseMetadata(path string, session model.SessionKey, v any, record func(*assemble.Recorder)) (provider.ParseResult, error) {
	f, err := os.Open(path)
	if err != nil {
		return provider.ParseResult{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxMetadataBytes+1))
	if err != nil {
		return provider.ParseResult{}, err
	}
	r := assemble.NewRecorder(session)
	switch {
	case len(data) > maxMetadataBytes:
		r.Diagnose("meta", model.DiagnosticBadRecord, fmt.Sprintf("session metadata exceeds %d bytes", maxMetadataBytes))
	case json.Unmarshal(data, v) != nil:
		r.Diagnose("meta", model.DiagnosticBadRecord, "session metadata is not JSON")
	default:
		record(&r)
	}
	return provider.ParseResult{Batch: r.Flush()}, nil
}
