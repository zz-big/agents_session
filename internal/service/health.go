package service

import (
	"context"
	"maps"
	"slices"

	"asx/internal/model"
	"asx/internal/store"
)

type AgentHealth struct {
	Agent            string        `json:"agent"`
	UnknownKinds     []UnknownKind `json:"unknown_kinds"`
	OtherDiagnostics []CodeCount   `json:"other_diagnostics"`
	SourcesFailed    int           `json:"sources_failed"`
	Version          *string       `json:"version"`
	VerifiedVersion  *string       `json:"verified_version"`
	NewerVersion     bool          `json:"newer_version"`
}

type RecordFormats struct {
	Verified        []VerifiedAgent
	CompareVersions func(a, b string) int
	UnknownKind     func(diagnosticKey string) string
}

type VerifiedAgent struct {
	Agent   model.Agent
	Version string
}

type UnknownKind struct {
	Kind    string `json:"kind"`
	Sources int    `json:"sources"`
}

type CodeCount struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

func (h AgentHealth) OK() bool {
	return len(h.UnknownKinds) == 0 && len(h.OtherDiagnostics) == 0 && h.SourcesFailed == 0 && !h.NewerVersion
}

const recentSessions = 100

func Health(ctx context.Context, s store.ReadOnly, formats RecordFormats) ([]AgentHealth, error) {
	diagnostics, err := s.Diagnostics(ctx, 0)
	if err != nil {
		return nil, err
	}
	unknown, other := map[string]map[string]int{}, map[string]map[string]int{}
	for _, d := range diagnostics {
		agent := string(d.Source.Agent)
		if d.Code == model.DiagnosticUnknownRecord {
			count(unknown, agent, formats.UnknownKind(d.Key))
		} else {
			count(other, agent, string(d.Code))
		}
	}
	failures, err := s.SourceErrors(ctx, 0)
	if err != nil {
		return nil, err
	}
	failed := map[string]int{}
	for _, e := range failures {
		failed[string(e.Ref.Agent)]++
	}
	var out []AgentHealth
	for _, verified := range formats.Verified {
		agent := string(verified.Agent)
		h := AgentHealth{Agent: agent, UnknownKinds: []UnknownKind{}, OtherDiagnostics: []CodeCount{}, SourcesFailed: failed[agent]}
		for _, kind := range slices.Sorted(maps.Keys(unknown[agent])) {
			h.UnknownKinds = append(h.UnknownKinds, UnknownKind{Kind: kind, Sources: unknown[agent][kind]})
		}
		for _, code := range slices.Sorted(maps.Keys(other[agent])) {
			h.OtherDiagnostics = append(h.OtherDiagnostics, CodeCount{Code: code, Count: other[agent][code]})
		}
		if h.Version, err = recentVersion(ctx, s, verified.Agent, formats.CompareVersions); err != nil {
			return nil, err
		}
		if verified.Version != "" {
			h.VerifiedVersion = new(verified.Version)
			h.NewerVersion = h.Version != nil && formats.CompareVersions(*h.Version, verified.Version) > 0
		}
		out = append(out, h)
	}
	return out, nil
}

func count(into map[string]map[string]int, agent, name string) {
	if into[agent] == nil {
		into[agent] = map[string]int{}
	}
	into[agent][name]++
}

func recentVersion(ctx context.Context, s store.Reader, agent model.Agent, compare func(a, b string) int) (*string, error) {
	page, err := s.ListSessions(ctx, store.SessionQuery{Filter: store.SessionFilter{Agents: []model.Agent{agent}}, Limit: recentSessions})
	if err != nil {
		return nil, err
	}
	var versions []string
	for _, row := range page.Sessions {
		if v := row.Session.AgentVersion; v != nil {
			versions = append(versions, *v)
		}
	}
	if len(versions) == 0 {
		return nil, nil
	}
	return new(slices.MaxFunc(versions, compare)), nil
}
