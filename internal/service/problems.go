package service

import "context"

type CaptureProblem struct {
	Agent         string  `json:"agent"`
	DisplayName   string  `json:"displayName"`
	UnknownKinds  int     `json:"unknownKinds"`
	SourcesFailed int     `json:"sourcesFailed"`
	Diagnostics   int     `json:"diagnostics"`
	NewerVersion  *string `json:"newerVersion"`
}

func (d *Desktop) CaptureProblems(ctx context.Context) ([]CaptureProblem, error) {
	health, err := d.health(ctx)
	if err != nil {
		return nil, err
	}
	out := []CaptureProblem{}
	for _, a := range d.agents {
		h, known := health[a.Agent]
		if !known || h.OK() {
			continue
		}
		problem := CaptureProblem{Agent: string(a.Agent), DisplayName: a.DisplayName, UnknownKinds: len(h.UnknownKinds), SourcesFailed: h.SourcesFailed}
		for _, c := range h.OtherDiagnostics {
			problem.Diagnostics += c.Count
		}
		if h.NewerVersion {
			problem.NewerVersion = h.Version
		}
		out = append(out, problem)
	}
	return out, nil
}
