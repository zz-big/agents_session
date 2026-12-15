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
	names := map[string]string{}
	for _, a := range d.agents {
		names[string(a.Agent)] = a.DisplayName
	}
	out := []CaptureProblem{}
	for _, h := range health {
		if h.OK() {
			continue
		}
		problem := CaptureProblem{Agent: h.Agent, DisplayName: names[h.Agent], UnknownKinds: len(h.UnknownKinds), SourcesFailed: h.SourcesFailed}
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
