package main

import (
	"context"
	"errors"
	"fmt"

	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/remote"
	"asx/internal/service"
	"asx/internal/store"
)

func openListed(cfg config.Config, d dependencies) ([]service.Machine, error) {
	hosts, err := remote.LoadMachines(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	machines := make([]service.Machine, 0, len(hosts))
	for _, host := range hosts {
		r, err := d.dial(host)
		if err != nil {
			return nil, err
		}
		machines = append(machines, service.Machine{Name: host, Reader: r})
	}
	return machines, nil
}

func openEverywhere(cfg config.Config, o options, d dependencies) ([]service.Machine, func() error, error) {
	if o.here {
		return nil, nil, errors.New("--here is a folder on this machine, not on the others; use --repo with --all")
	}
	listed, err := openListed(cfg, d)
	if err != nil {
		return nil, nil, err
	}
	s, closeFn, err := d.open(cfg)
	if err != nil {
		if len(listed) == 0 {
			return nil, nil, err
		}
		warn(d, []service.MachineError{{Err: err}})
		return listed, func() error { return nil }, nil
	}
	return append([]service.Machine{{Reader: s.Reader()}}, listed...), closeFn, nil
}

func warn(d dependencies, failed []service.MachineError) {
	for _, f := range failed {
		fmt.Fprintf(d.stderr, "asx: skipped %s: %v\n", service.MachineLabel(f.Machine), f.Err)
	}
}

func readerOf(machines []service.Machine, name string) store.Reader {
	for _, m := range machines {
		if m.Name == name {
			return m.Reader
		}
	}
	return machines[0].Reader
}

func placeRefs(ctx context.Context, cfg config.Config, o options, d dependencies) ([]service.Machine, []service.Placed[model.SessionKey], func() error, error) {
	if o.all {
		machines, closeFn, err := openEverywhere(cfg, o, d)
		if err != nil {
			return nil, nil, nil, err
		}
		placed, err := placeEverywhere(ctx, machines, o, d)
		if err != nil {
			return nil, nil, nil, errors.Join(err, closeFn())
		}
		return machines, placed, closeFn, nil
	}
	s, closeFn, err := openSessions(cfg, o, d)
	if err != nil {
		return nil, nil, nil, err
	}
	machines := []service.Machine{{Name: o.machine, Reader: s.Reader()}}
	placed, err := placeHere(ctx, cfg, s, &machines, o, d)
	if err != nil {
		return nil, nil, nil, errors.Join(err, closeFn())
	}
	return machines, placed, closeFn, nil
}

func placeEverywhere(ctx context.Context, machines []service.Machine, o options, d dependencies) ([]service.Placed[model.SessionKey], error) {
	placed := make([]service.Placed[model.SessionKey], len(o.args))
	for i, ref := range o.args {
		n, isLatest, err := parseLatest(ref)
		if err != nil {
			return nil, err
		}
		var failed []service.MachineError
		if isLatest {
			placed[i], failed, err = service.LatestEverywhere(ctx, machines, o.filter, n)
		} else {
			key, keyErr := parseReference(ref)
			if keyErr != nil {
				return nil, keyErr
			}
			placed[i].Value = key
			placed[i].Machine, failed, err = service.Locate(ctx, machines, key)
		}
		warn(d, failed)
		if err != nil {
			return nil, err
		}
	}
	return placed, nil
}

func placeHere(ctx context.Context, cfg config.Config, s *service.Sessions, machines *[]service.Machine, o options, d dependencies) ([]service.Placed[model.SessionKey], error) {
	keys, err := resolve(ctx, s, o.args, o.filter)
	if err != nil {
		return nil, err
	}
	placed := make([]service.Placed[model.SessionKey], len(keys))
	var listed []service.Machine
	for i, key := range keys {
		placed[i] = service.Placed[model.SessionKey]{Machine: o.machine, Value: key}
		if o.machine != "" {
			continue
		}
		if _, isLatest, _ := parseLatest(o.args[i]); isLatest {
			continue
		}
		if _, err := s.Get(ctx, key); !errors.Is(err, store.ErrNotFound) {
			if err != nil {
				return nil, err
			}
			continue
		}
		if listed == nil {
			if listed, err = openListed(cfg, d); err != nil {
				return nil, err
			}
		}
		at, failed, err := service.Locate(ctx, listed, key)
		warn(d, failed)
		if err != nil {
			continue
		}
		fmt.Fprintf(d.stderr, "asx: %s/%s is on %s\n", key.Agent, key.NativeID, at)
		placed[i].Machine = at
		if !hasMachine(*machines, at) {
			*machines = append(*machines, service.Machine{Name: at, Reader: readerOf(listed, at)})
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
