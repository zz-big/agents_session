package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"asx/internal/config"
	"asx/internal/remote"
	"asx/internal/service"
)

type remoteReport struct {
	Host      string `json:"host"`
	Reachable bool   `json:"reachable"`
	Sessions  int    `json:"sessions"`
	Error     string `json:"error,omitempty"`
	hint      string
}

type remoteOverview struct {
	Serving  bool           `json:"serving"`
	Machines []remoteReport `json:"machines"`
}

func servingHere(cfg config.Config) (bool, error) {
	return remote.Serving(remote.AccessFile(cfg.DataDir))
}

func remoteCommand(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
	switch {
	case len(o.args) == 1 && o.args[0] == "serve":
		return serveRemote(ctx, w, cfg, d)
	case len(o.args) == 2 && o.args[0] == "serve":
		return serveOff(ctx, w, cfg, d)
	case len(o.args) == 1 && o.args[0] == "devices":
		return remoteDevices(w, cfg, o, d.location)
	case len(o.args) == 2 && o.args[0] == "allow":
		return changeDevice(w, cfg, o.args[1], (*remote.Access).Allow, "allowed")
	case len(o.args) == 2 && o.args[0] == "block":
		return changeDevice(w, cfg, o.args[1], (*remote.Access).Block, "blocked")
	case len(o.args) == 2 && o.args[0] == "add":
		host := o.args[1]
		_, sessions, err := listedMachines(cfg, d).Add(ctx, host)
		if err != nil {
			return err
		}
		if o.json {
			return writeJSON(w, remoteReport{Host: host, Reachable: true, Sessions: sessions})
		}
		_, err = fmt.Fprintf(w, "added %s (%d sessions); asx list --all includes it\n", host, sessions)
		return err
	case len(o.args) == 2 && o.args[0] == "remove":
		if _, err := listedMachines(cfg, d).Drop(o.args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(w, "removed %s\n", o.args[1])
		return err
	}
	serving, err := servingHere(cfg)
	if err != nil {
		return err
	}
	listed := listedMachines(cfg, d)
	hosts, err := listed.List()
	if err != nil {
		return err
	}
	overview := remoteOverview{Serving: serving, Machines: make([]remoteReport, len(hosts))}
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Go(func() { overview.Machines[i] = report(ctx, listed, host) })
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.json {
		return writeJSON(w, overview)
	}
	return printRemote(w, overview)
}

func report(ctx context.Context, listed *service.Machines, host string) remoteReport {
	p, err := listed.Probe(ctx, host)
	if err != nil {
		return remoteReport{Host: host, Error: err.Error(), hint: unreachableHint(err)}
	}
	return remoteReport{Host: host, Reachable: p.Online, Sessions: p.Sessions, Error: p.Error, hint: problemHint(p.Problem)}
}

func printRemote(w io.Writer, v remoteOverview) error {
	if len(v.Machines) == 0 {
		fmt.Fprintln(w, "no other machines; add one with asx remote add <host>")
	}
	for _, m := range v.Machines {
		if m.Reachable {
			fmt.Fprintf(w, "%s  %d sessions\n", m.Host, m.Sessions)
			continue
		}
		fmt.Fprintf(w, "%s  %s\n", m.Host, m.Error)
		for line := range strings.Lines(m.hint) {
			fmt.Fprint(w, "  ", line)
		}
	}
	if v.Serving {
		fmt.Fprintln(w, "remote access to this machine is on; asx remote serve off turns it off")
	}
	return nil
}
