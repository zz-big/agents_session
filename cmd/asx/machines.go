package main

import (
	"context"
	"errors"
	"fmt"

	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/service"
	"asx/internal/store"
)

func openReader(cfg config.Config, o query, d dependencies) (store.Reader, func() error, error) {
	if o.machine == "" {
		return d.open(cfg)
	}
	if o.here {
		return nil, nil, fmt.Errorf("--here is a folder on this machine, not on %s; use --repo", o.machine)
	}
	r, err := d.dial(o.machine)
	if err != nil {
		return nil, nil, err
	}
	return r, func() error { return nil }, nil
}

func withReader(cfg config.Config, o query, d dependencies, f func(store.Reader, store.SessionFilter) error) error {
	filter, err := o.sessionFilter(d)
	if err != nil {
		return err
	}
	r, closeFn, err := openReader(cfg, o, d)
	if err != nil {
		return err
	}
	return errors.Join(f(r, filter), closeFn())
}

func place(ctx context.Context, r store.Reader, filter store.SessionFilter, args []string) ([]model.SessionKey, error) {
	refs := make([]service.Ref, len(args))
	for i, arg := range args {
		ref, err := parseRef(arg)
		if err != nil {
			return nil, err
		}
		refs[i] = ref
	}
	return service.Place(ctx, r, refs, filter)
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
