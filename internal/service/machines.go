package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"asx/internal/projects"
	"asx/internal/remote"
	"asx/internal/store"
)

type MachineReader interface {
	store.Reader
	Projects(ctx context.Context) ([]string, error)
}

type localMachine struct {
	store.Reader
	selected func() []string
}

func (l *localMachine) Projects(context.Context) ([]string, error) { return l.selected(), nil }

func Local(r store.Reader, selected func() []string) MachineReader {
	return &localMachine{Reader: r, selected: selected}
}

var ErrNoLocalMachine = errors.New("service: this machine's database is not open")

type Machines struct {
	dataDir string
	local   MachineReader
	dial    func(host string) (MachineReader, error)

	mu   sync.Mutex
	open map[string]MachineReader
}

func NewMachines(dataDir string, local MachineReader, dial func(host string) (MachineReader, error)) *Machines {
	return &Machines{dataDir: dataDir, local: local, dial: dial, open: map[string]MachineReader{}}
}

func (m *Machines) List() ([]string, error) { return remote.LoadMachines(m.dataDir) }

func (m *Machines) Reader(host string) (MachineReader, error) {
	if host == "" {
		if m.local == nil {
			return nil, ErrNoLocalMachine
		}
		return m.local, nil
	}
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

func (m *Machines) Listed() ([]Machine, []MachineError, error) {
	hosts, err := m.List()
	if err != nil {
		return nil, nil, err
	}
	var out []Machine
	var failed []MachineError
	for _, host := range hosts {
		r, err := m.reader(host)
		if err != nil {
			failed = append(failed, MachineError{Machine: host, Err: err})
			continue
		}
		out = append(out, Machine{Name: host, Reader: r})
	}
	return out, failed, nil
}

func (m *Machines) Add(ctx context.Context, host string) (hosts []string, sessions int, err error) {
	if err := remote.ValidHost(host); err != nil {
		return nil, 0, err
	}
	r, err := m.dial(host)
	if err != nil {
		return nil, 0, err
	}
	counts, err := r.Counts(ctx)
	if err != nil {
		return nil, 0, err
	}
	if hosts, err = remote.AddMachine(m.dataDir, host); err != nil {
		return nil, 0, err
	}
	m.mu.Lock()
	if _, ok := m.open[host]; !ok {
		m.open[host] = r
	}
	m.mu.Unlock()
	return hosts, counts.Sessions, nil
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
	Online   bool           `json:"online"`
	Sessions int            `json:"sessions"`
	Problem  MachineProblem `json:"problem"`
	Error    string         `json:"error"`
}

type MachineAdd struct {
	Machines []string       `json:"machines"`
	Problem  MachineProblem `json:"problem"`
}

type MachineProblem string

const (
	ProblemNone        MachineProblem = ""
	ProblemInvalidName MachineProblem = "invalidName"
	ProblemNotFound    MachineProblem = "notFound"
	ProblemNoAnswer    MachineProblem = "noAnswer"
	ProblemNotServing  MachineProblem = "notServing"
	ProblemForbidden   MachineProblem = "forbidden"
)

func ProblemOf(err error) MachineProblem {
	var u remote.Unreachable
	switch {
	case errors.As(err, &u):
		return map[remote.Reason]MachineProblem{remote.NotFound: ProblemNotFound, remote.NoAnswer: ProblemNoAnswer, remote.NotServing: ProblemNotServing}[u.Reason]
	case errors.Is(err, remote.ErrForbidden):
		return ProblemForbidden
	case errors.Is(err, remote.ErrInvalidHost):
		return ProblemInvalidName
	}
	return ProblemNone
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
	if problem := ProblemOf(err); problem != ProblemNone {
		return MachineAdd{Problem: problem}, nil
	}
	return MachineAdd{Machines: hosts}, err
}

func (d *Desktop) RemoveMachine(host string) (MachineList, error) {
	hosts, err := d.machines.Drop(host)
	d.forget(host)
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

func (d *Desktop) selected(ctx context.Context, machine string) ([]string, error) {
	d.projectsMu.Lock()
	cached, ok := d.projects[machine]
	d.projectsMu.Unlock()
	if ok {
		return cached, nil
	}
	return d.fetchSelected(ctx, machine)
}

func (d *Desktop) fetchSelected(ctx context.Context, machine string) ([]string, error) {
	r, err := d.machines.Reader(machine)
	if err != nil {
		return nil, err
	}
	paths, err := r.Projects(ctx)
	if err != nil {
		return nil, err
	}
	selected := cleanSorted(paths)
	d.remember(machine, selected)
	return selected, nil
}

func (d *Desktop) remember(machine string, selected []string) {
	d.projectsMu.Lock()
	d.projects[machine] = selected
	d.projectsMu.Unlock()
}

func (d *Desktop) forget(machine string) {
	d.projectsMu.Lock()
	delete(d.projects, machine)
	d.projectsMu.Unlock()
}

func cleanSorted(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, filepath.Clean(p))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (d *Desktop) owner(ctx context.Context, machine string) (func(string) string, error) {
	selected, err := d.selected(ctx, machine)
	if err != nil {
		return nil, err
	}
	isSelected := func(path string) bool { _, ok := slices.BinarySearch(selected, path); return ok }
	return func(cwd string) string { return projects.Covering(isSelected, cwd) }, nil
}
