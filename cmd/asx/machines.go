package main

import (
	"context"
	"errors"
	"fmt"

	"asx/internal/config"
	"asx/internal/service"
	"asx/internal/store"
)

type opened struct {
	filter   store.SessionFilter
	machines []service.Machine
	more     func() ([]service.Machine, []service.MachineError, error)
}

func openMachines(cfg config.Config, o query, d dependencies) (opened, func() error, error) {
	noop := func() error { return nil }
	switch {
	case o.machine != "":
		if o.here {
			return opened{}, nil, fmt.Errorf("--here is a folder on this machine, not on %s; use --repo", o.machine)
		}
		r, err := d.dial(o.machine)
		if err != nil {
			return opened{}, nil, err
		}
		return opened{machines: []service.Machine{{Name: o.machine, Reader: r}}}, noop, nil
	case o.all:
		if o.here {
			return opened{}, nil, errors.New("--here is a folder on this machine, not on the others; use --repo with --all")
		}
		listed, failed, err := listedMachines(cfg, d).Listed()
		if err != nil {
			return opened{}, nil, err
		}
		warn(d, failed)
		r, closeFn, err := d.open(cfg)
		if err != nil {
			if len(listed) == 0 {
				return opened{}, nil, err
			}
			warn(d, []service.MachineError{{Err: err}})
			return opened{machines: listed}, noop, nil
		}
		return opened{machines: append([]service.Machine{{Reader: r}}, listed...)}, closeFn, nil
	}
	r, closeFn, err := d.open(cfg)
	if err != nil {
		return opened{}, nil, err
	}
	return opened{machines: []service.Machine{{Reader: r}}, more: listedMachines(cfg, d).Listed}, closeFn, nil
}

func withMachines(cfg config.Config, o query, d dependencies, f func(opened) error) error {
	filter, err := o.sessionFilter(d)
	if err != nil {
		return err
	}
	m, closeFn, err := openMachines(cfg, o, d)
	if err != nil {
		return err
	}
	m.filter = filter
	return errors.Join(f(m), closeFn())
}

func warn(d dependencies, failed []service.MachineError) {
	for _, f := range failed {
		fmt.Fprintf(d.stderr, "asx: skipped %s: %v\n", service.MachineLabel(f.Machine), f.Err)
	}
}

func place(ctx context.Context, m opened, args []string, d dependencies) (service.Placement, error) {
	refs := make([]service.Ref, len(args))
	for i, arg := range args {
		ref, err := parseRef(arg)
		if err != nil {
			return service.Placement{}, err
		}
		refs[i] = ref
	}
	placed, err := service.Place(ctx, m.machines, m.more, refs, m.filter)
	warn(d, placed.Failed)
	if err != nil {
		return service.Placement{}, err
	}
	for _, p := range placed.Sessions {
		if !hasMachine(m.machines, p.Machine) {
			fmt.Fprintf(d.stderr, "asx: %s/%s is on %s\n", p.Value.Agent, p.Value.NativeID, p.Machine)
		}
	}
	return placed, nil
}

func hasMachine(machines []service.Machine, name string) bool {
	for _, m := range machines {
		if m.Name == name {
			return true
		}
	}
	return false
}

func parseRef(arg string) (service.Ref, error) {
	n, isLatest, err := parseLatest(arg)
	if err != nil {
		return service.Ref{}, err
	}
	if isLatest {
		return service.Ref{Latest: true, Back: n}, nil
	}
	key, err := parseReference(arg)
	if err != nil {
		return service.Ref{}, err
	}
	return service.Ref{Key: key}, nil
}
