package service

import (
	"context"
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

func DialMachine(host string) (MachineReader, error) { return remote.Dial(host) }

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

func (m *Machines) Add(ctx context.Context, host string) ([]string, error) {
	if err := remote.ValidHost(host); err != nil {
		return nil, err
	}
	r, err := m.reader(host)
	if err != nil {
		return nil, err
	}
	if _, err := r.Counts(ctx); err != nil {
		return nil, err
	}
	return remote.AddMachine(m.dataDir, host)
}

func (m *Machines) Remove(host string) ([]string, error) {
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
	Online bool   `json:"online"`
	Error  string `json:"error"`
}

func (d *Desktop) Machines() (MachineList, error) {
	hosts, err := d.machines.List()
	return MachineList{Machines: hosts}, err
}

func (d *Desktop) ProbeMachine(ctx context.Context, host string) (MachineProbe, error) {
	r, err := d.machines.Reader(host)
	if err != nil {
		return MachineProbe{}, err
	}
	if _, err := r.Counts(ctx); err != nil {
		if ctx.Err() != nil {
			return MachineProbe{}, ctx.Err()
		}
		return MachineProbe{Error: err.Error()}, nil
	}
	return MachineProbe{Online: true}, nil
}

func (d *Desktop) AddMachine(ctx context.Context, host string) (MachineList, error) {
	hosts, err := d.machines.Add(ctx, host)
	return MachineList{Machines: hosts}, err
}

func (d *Desktop) RemoveMachine(host string) (MachineList, error) {
	hosts, err := d.machines.Remove(host)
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
