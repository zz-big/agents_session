package tailnet

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"syscall"

	"tailscale.com/client/local"
	"tailscale.com/tsnet"
	"tailscale.com/types/logger"

	"asx/internal/remote"
)

type tailnetNode struct {
	srv *tsnet.Server
	lc  *local.Client
}

func connectTailnet(dir, name string) (node, error) {
	srv := &tsnet.Server{Dir: dir, Hostname: name, Logf: logger.Discard, UserLogf: logger.Discard}
	if err := srv.Start(); err != nil {
		return nil, err
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return nil, errors.Join(err, srv.Close())
	}
	return &tailnetNode{srv: srv, lc: lc}, nil
}

func (n *tailnetNode) listen() (net.Listener, error) { return n.srv.Listen("tcp", ":80") }

func (n *tailnetNode) backend(ctx context.Context) (string, string, string, error) {
	st, err := n.lc.StatusWithoutPeers(ctx)
	if err != nil {
		return "", "", "", err
	}
	dnsName := ""
	if st.Self != nil {
		dnsName = st.Self.DNSName
	}
	return st.BackendState, st.AuthURL, dnsName, nil
}

func (n *tailnetNode) self(ctx context.Context) (remote.Self, bool, error) {
	st, err := n.lc.StatusWithoutPeers(ctx)
	if err != nil {
		return remote.Self{}, false, err
	}
	if st.BackendState != "Running" || st.Self == nil {
		return remote.Self{}, false, nil
	}
	return remote.Self{UserID: strconv.FormatInt(int64(st.Self.UserID), 10), Tagged: st.Self.IsTagged()}, true, nil
}

func (n *tailnetNode) whois(ctx context.Context, addr string) (remote.Peer, error) {
	who, err := n.lc.WhoIs(ctx, addr)
	if err != nil {
		return remote.Peer{}, err
	}
	if who.Node == nil || who.UserProfile == nil {
		return remote.Peer{}, errors.New("no node or user for caller")
	}
	return remote.Peer{
		ID: string(who.Node.StableID), Name: who.Node.ComputedName, User: who.UserProfile.LoginName,
		UserID: strconv.FormatInt(int64(who.Node.User), 10), Tagged: who.Node.IsTagged(),
	}, nil
}

func (n *tailnetNode) peers(ctx context.Context) ([]peer, error) {
	st, err := n.lc.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]peer, 0, len(st.Peer))
	for _, p := range st.Peer {
		name, _, _ := strings.Cut(strings.TrimSuffix(p.DNSName, "."), ".")
		out = append(out, peer{name: strings.ToLower(name), hostname: strings.ToLower(p.HostName), online: p.Online,
			mine: st.Self != nil && p.UserID == st.Self.UserID})
	}
	return out, nil
}

func (n *tailnetNode) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	c, err := n.srv.Dial(ctx, network, addr)
	return c, systemDialError(err)
}

const netstackRefused = "connection was refused"

func systemDialError(err error) error {
	var op *net.OpError
	if errors.As(err, &op) && op.Err != nil && op.Err.Error() == netstackRefused {
		return &net.OpError{Op: op.Op, Net: op.Net, Source: op.Source, Addr: op.Addr, Err: syscall.ECONNREFUSED}
	}
	return err
}

func (n *tailnetNode) logout(ctx context.Context) error { return n.lc.Logout(ctx) }

func (n *tailnetNode) close() error { return n.srv.Close() }
