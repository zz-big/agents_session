package remote

import (
	"fmt"
	"path/filepath"
	"slices"
)

const machinesFile = "machines.json"

var ErrUnknownMachine = fmt.Errorf("remote: no such machine")

type machineList struct {
	Hosts []string `json:"hosts"`
}

func MachinesFile(dataDir string) string { return filepath.Join(dataDir, machinesFile) }

func LoadMachines(dataDir string) ([]string, error) {
	var list machineList
	if _, err := readJSON(MachinesFile(dataDir), &list); err != nil {
		return nil, err
	}
	for _, host := range list.Hosts {
		if err := ValidHost(host); err != nil {
			return nil, err
		}
	}
	if list.Hosts == nil {
		return []string{}, nil
	}
	return list.Hosts, nil
}

func AddMachine(dataDir, host string) ([]string, error) {
	if err := ValidHost(host); err != nil {
		return nil, err
	}
	hosts, err := LoadMachines(dataDir)
	if err != nil {
		return nil, err
	}
	if slices.Contains(hosts, host) {
		return hosts, nil
	}
	hosts = append(hosts, host)
	return hosts, writeJSON(MachinesFile(dataDir), machineList{Hosts: hosts})
}

func RemoveMachine(dataDir, host string) ([]string, error) {
	hosts, err := LoadMachines(dataDir)
	if err != nil {
		return nil, err
	}
	i := slices.Index(hosts, host)
	if i < 0 {
		return nil, fmt.Errorf("%w: %s", ErrUnknownMachine, host)
	}
	hosts = slices.Delete(hosts, i, i+1)
	return hosts, writeJSON(MachinesFile(dataDir), machineList{Hosts: hosts})
}
