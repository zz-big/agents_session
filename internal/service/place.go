package service

import (
	"context"
	"errors"

	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/store"
)

type Ref struct {
	Key    model.SessionKey
	Latest bool
	Back   int
}

type Placement struct {
	Machines []Machine
	Sessions []Placed[model.SessionKey]
	Failed   []MachineError
}

func Place(ctx context.Context, machines []Machine, more func() ([]Machine, []MachineError, error), refs []Ref, filter store.SessionFilter) (Placement, error) {
	out := Placement{Machines: append([]Machine(nil), machines...), Sessions: make([]Placed[model.SessionKey], len(refs))}
	newest, err := newestFor(ctx, machines, refs, filter, &out.Failed)
	if err != nil {
		return out, err
	}
	var elsewhere []Machine
	looked := false
	for i, ref := range refs {
		if ref.Latest {
			if ref.Back >= len(newest) {
				return out, readview.NotFound(latestName(ref.Back))
			}
			out.Sessions[i] = newest[ref.Back]
			continue
		}
		at, failed, err := Locate(ctx, machines, ref.Key)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return out, err
		}
		out.Failed = append(out.Failed, failed...)
		if err != nil && more != nil {
			if !looked {
				var moreFailed []MachineError
				if elsewhere, moreFailed, err = more(); err != nil {
					return out, err
				}
				out.Failed = append(out.Failed, moreFailed...)
				looked = true
			}
			at, failed, err = Locate(ctx, elsewhere, ref.Key)
			out.Failed = append(out.Failed, failed...)
			if err == nil {
				out.Machines = addMachine(out.Machines, elsewhere, at)
			} else {
				err = readview.NotFound("session " + string(ref.Key.Agent) + "/" + ref.Key.NativeID)
			}
		}
		if err != nil {
			return out, err
		}
		out.Sessions[i] = Placed[model.SessionKey]{Machine: at, Value: ref.Key}
	}
	return out, nil
}

func newestFor(ctx context.Context, machines []Machine, refs []Ref, filter store.SessionFilter, failed *[]MachineError) ([]Placed[model.SessionKey], error) {
	count := 0
	for _, ref := range refs {
		if ref.Latest {
			count = max(count, ref.Back+1)
		}
	}
	if count == 0 {
		return nil, nil
	}
	newest, more, err := newestEverywhere(ctx, machines, filter, count)
	*failed = append(*failed, more...)
	return newest, err
}

func addMachine(to, from []Machine, name string) []Machine {
	for _, m := range to {
		if m.Name == name {
			return to
		}
	}
	for _, m := range from {
		if m.Name == name {
			return append(to, m)
		}
	}
	return to
}
