package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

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

type remoteSub struct {
	words  []string
	params int
	json   bool
	run    func(ctx context.Context, w io.Writer, cfg config.Config, c common, params []string, d dependencies) error
}

var remoteSubs = []remoteSub{
	{nil, 0, true, remoteOverviewCommand},
	{[]string{"add"}, 1, true, remoteAdd},
	{[]string{"remove"}, 1, false, remoteRemove},
	{[]string{"serve"}, 0, false, func(ctx context.Context, w io.Writer, cfg config.Config, _ common, _ []string, d dependencies) error {
		return serveRemote(ctx, w, cfg, d)
	}},
	{[]string{"serve", "off"}, 0, false, func(ctx context.Context, w io.Writer, cfg config.Config, _ common, _ []string, d dependencies) error {
		return serveOff(ctx, w, cfg, d)
	}},
	{[]string{"devices"}, 0, true, func(_ context.Context, w io.Writer, cfg config.Config, c common, _ []string, d dependencies) error {
		return remoteDevices(w, cfg, c.json, d.location)
	}},
	{[]string{"allow"}, 1, false, func(_ context.Context, w io.Writer, cfg config.Config, _ common, params []string, _ dependencies) error {
		return changeDevice(w, cfg, params[0], (*remote.Access).Allow, "allowed")
	}},
	{[]string{"block"}, 1, false, func(_ context.Context, w io.Writer, cfg config.Config, _ common, params []string, _ dependencies) error {
		return changeDevice(w, cfg, params[0], (*remote.Access).Block, "blocked")
	}},
}

func remoteUsage() []usage {
	return []usage{
		{"remote [add|remove <host>]", "list, add or remove your other machines and whether they answer"},
		{"remote serve [off]", "let your other devices query this machine over Tailscale, or stop that"},
		{"remote devices", "list devices that connected to this machine"},
		{"remote allow|block <id>", "let a device in or keep it out"},
	}
}

func remoteSubOf(args []string) (remoteSub, bool) {
	for _, sub := range remoteSubs {
		if len(args) == len(sub.words)+sub.params && slices.Equal(args[:len(sub.words)], sub.words) {
			return sub, true
		}
	}
	return remoteSub{}, false
}

type remoteOptions struct{}

func bindRemote(_ *flag.FlagSet, _ *remoteOptions, c *common, _ *time.Location) func() error {
	return func() error {
		sub, ok := remoteSubOf(c.args)
		if !ok {
			return errors.New("usage: asx remote [add <host> | remove <host> | serve [off] | devices | allow <id> | block <id>]")
		}
		if c.json && !sub.json {
			return fmt.Errorf("remote %s has no --json", c.args[0])
		}
		return nil
	}
}

func remoteCommand(ctx context.Context, w io.Writer, cfg config.Config, c common, _ remoteOptions, d dependencies) error {
	sub, _ := remoteSubOf(c.args)
	return sub.run(ctx, w, cfg, c, c.args[len(sub.words):], d)
}

func remoteAdd(ctx context.Context, w io.Writer, cfg config.Config, c common, params []string, d dependencies) error {
	host := params[0]
	_, sessions, err := listedMachines(cfg, d).Add(ctx, host)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(w, remoteReport{Host: host, Reachable: true, Sessions: sessions})
	}
	_, err = fmt.Fprintf(w, "added %s (%d sessions); query it with --machine %s\n", host, sessions, host)
	return err
}

func remoteRemove(_ context.Context, w io.Writer, cfg config.Config, _ common, params []string, d dependencies) error {
	if _, err := listedMachines(cfg, d).Drop(params[0]); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "removed %s\n", params[0])
	return err
}

func remoteOverviewCommand(ctx context.Context, w io.Writer, cfg config.Config, c common, _ []string, d dependencies) error {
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
	if c.json {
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
