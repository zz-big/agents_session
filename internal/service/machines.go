package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"asx/internal/remote"
	"asx/internal/store"
)

type MachineReader interface {
	store.Reader
	Projects(ctx context.Context) ([]string, error)
}

type Machines struct {
	dataDir string
	dial    func(host string) (MachineReader, error)

	mu   sync.Mutex
	open map[string]MachineReader
}

func NewMachines(dataDir string, dial func(host string) (MachineReader, error)) *Machines {
	return &Machines{dataDir: dataDir, dial: dial, open: map[string]MachineReader{}}
}

func (m *Machines) List() ([]string, error) { return remote.LoadMachines(m.dataDir) }

func (m *Machines) Reader(host string) (MachineReader, error) {
	hosts, err := m.List()
	if err != nil {
		return nil, err
	}
	if !slices.Contains(hosts, host) {
		return nil, fmt.Errorf("%w: %s", remote.ErrUnknownMachine, host)
	}
	return m.reader(host)
}

func (m *Machines) reader(host string) (MachineReader, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.open[host]; ok {
		return r, nil
	}
	r, err := m.dial(host)
	if err != nil {
		return nil, err
	}
	m.open[host] = r
	return r, nil
}

func (m *Machines) Open() ([]Machine, error) {
	hosts, err := m.List()
	if err != nil {
		return nil, err
	}
	out := make([]Machine, 0, len(hosts))
	for _, host := range hosts {
		r, err := m.reader(host)
		if err != nil {
			return nil, err
		}
		out = append(out, Machine{Name: host, Reader: r})
	}
	return out, nil
}

func (m *Machines) Add(ctx context.Context, host string) (hosts []string, sessions int, err error) {
	if err := remote.ValidHost(host); err != nil {
		return nil, 0, err
	}
	r, err := m.reader(host)
	if err != nil {
		return nil, 0, err
	}
	counts, err := r.Counts(ctx)
	if err != nil {
		return nil, 0, err
	}
	hosts, err = remote.AddMachine(m.dataDir, host)
	return hosts, counts.Sessions, err
}

func (m *Machines) Probe(ctx context.Context, host string) (MachineProbe, error) {
	r, err := m.Reader(host)
	if err != nil {
		return MachineProbe{}, err
	}
	counts, err := r.Counts(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return MachineProbe{}, ctx.Err()
		}
		return MachineProbe{Problem: ProblemOf(err), Error: err.Error()}, nil
	}
	return MachineProbe{Online: true, Sessions: counts.Sessions}, nil
}

func (m *Machines) Drop(host string) ([]string, error) {
	hosts, err := remote.RemoveMachine(m.dataDir, host)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	delete(m.open, host)
	m.mu.Unlock()
	return hosts, nil
}

type MachineList struct {
	Machines []string `json:"machines"`
}

type MachineProbe struct {
	Online   bool   `json:"online"`
	Sessions int    `json:"sessions"`
	Problem  string `json:"problem"`
	Error    string `json:"error"`
}

type MachineAdd struct {
	Machines []string `json:"machines"`
	Problem  string   `json:"problem"`
}

const (
	ProblemInvalidName = "invalidName"
	ProblemNotFound    = "notFound"
	ProblemNoAnswer    = "noAnswer"
	ProblemNotServing  = "notServing"
	ProblemForbidden   = "forbidden"
)

func ProblemOf(err error) string {
	var u remote.Unreachable
	switch {
	case errors.As(err, &u):
		return map[remote.Reason]string{remote.NotFound: ProblemNotFound, remote.NoAnswer: ProblemNoAnswer, remote.NotServing: ProblemNotServing}[u.Reason]
	case errors.Is(err, remote.ErrForbidden):
		return ProblemForbidden
	case errors.Is(err, remote.ErrInvalidHost):
		return ProblemInvalidName
	}
	return ""
}

func (d *Desktop) Machines() (MachineList, error) {
	hosts, err := d.machines.List()
	return MachineList{Machines: hosts}, err
}

func (d *Desktop) ProbeMachine(ctx context.Context, host string) (MachineProbe, error) {
	return d.machines.Probe(ctx, host)
}

func (d *Desktop) AddMachine(ctx context.Context, host string) (MachineAdd, error) {
	hosts, _, err := d.machines.Add(ctx, host)
	if problem := ProblemOf(err); problem != "" {
		return MachineAdd{Problem: problem}, nil
	}
	return MachineAdd{Machines: hosts}, err
}

func (d *Desktop) RemoveMachine(host string) (MachineList, error) {
	hosts, err := d.machines.Drop(host)
	return MachineList{Machines: hosts}, err
}

func (d *Desktop) DiscoverMachines(ctx context.Context) ([]string, error) {
	found, err := d.remote.Machines(ctx)
	if err != nil {
		return nil, err
	}
	known, err := d.machines.List()
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, host := range found {
		if !slices.Contains(known, host) {
			out = append(out, host)
		}
	}
	return out, nil
}

func (d *Desktop) reader(machine string) (store.Reader, error) {
	if machine == "" {
		return d.r, nil
	}
	return d.machines.Reader(machine)
}

func (d *Desktop) selected(ctx context.Context, machine string) ([]string, error) {
	if machine == "" {
		return d.scope.Selected(), nil
	}
	r, err := d.machines.Reader(machine)
	if err != nil {
		return nil, err
	}
	paths, err := r.Projects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, filepath.Clean(p))
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func (d *Desktop) owner(ctx context.Context, machine string) (func(string) string, error) {
	if machine == "" {
		return d.scope.Owner, nil
	}
	selected, err := d.selected(ctx, machine)
	if err != nil {
		return nil, err
	}
	return func(cwd string) string { return covering(selected, cwd) }, nil
}

func covering(selected []string, cwd string) string {
	if cwd == "" {
		return ""
	}
	for path := filepath.Clean(cwd); ; path = filepath.Dir(path) {
		if slices.Contains(selected, path) {
			return path
		}
		if filepath.Dir(path) == path {
			return ""
		}
	}
}
