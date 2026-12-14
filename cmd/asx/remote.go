package main

import (
	"context"
	"fmt"
	"io"

	"asx/internal/config"
	"asx/internal/remote"
)

type remoteReport struct {
	Host      string `json:"host"`
	Reachable bool   `json:"reachable"`
	Sessions  int    `json:"sessions"`
	Error     string `json:"error,omitempty"`
	Serving   bool   `json:"serving"`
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
	case len(o.args) == 1:
		if err := d.clearTarget(cfg.DataDir); err != nil {
			return err
		}
		return printRemote(w, o, remoteReport{})
	case len(o.args) == 2 && o.args[0] == "use":
		report, err := probe(ctx, d, o.args[1])
		if err != nil {
			return err
		}
		if err := d.saveTarget(cfg.DataDir, o.args[1]); err != nil {
			return err
		}
		return printRemote(w, o, report)
	}
	serving, err := servingHere(cfg)
	if err != nil {
		return err
	}
	host, err := d.target(cfg.DataDir)
	if err != nil {
		return err
	}
	if host == "" {
		return printRemote(w, o, remoteReport{Serving: serving})
	}
	report, err := probe(ctx, d, host)
	if err != nil {
		report = remoteReport{Host: host, Error: err.Error()}
	}
	report.Serving = serving
	if err := printRemote(w, o, report); err != nil {
		return err
	}
	if o.json {
		return nil
	}
	_, err = io.WriteString(w, unreachableHint(err))
	return err
}

func probe(ctx context.Context, d dependencies, host string) (remoteReport, error) {
	r, err := d.dial(host)
	if err != nil {
		return remoteReport{}, err
	}
	counts, err := r.Counts(ctx)
	if err != nil {
		return remoteReport{}, err
	}
	return remoteReport{Host: host, Reachable: true, Sessions: counts.Sessions}, nil
}

func printRemote(w io.Writer, o options, r remoteReport) error {
	if o.json {
		return writeJSON(w, r)
	}
	var err error
	switch {
	case r.Host == "":
		_, err = fmt.Fprintln(w, "querying this machine; to query another: asx remote use <host>")
	case r.Reachable:
		_, err = fmt.Fprintf(w, "querying %s (%d sessions); --local queries this machine\n", r.Host, r.Sessions)
	default:
		_, err = fmt.Fprintf(w, "%s\n--local queries this machine; asx remote off stops using it\n", r.Error)
	}
	if err != nil || !r.Serving {
		return err
	}
	_, err = fmt.Fprintln(w, "remote access to this machine is on; asx remote serve off turns it off")
	return err
}
