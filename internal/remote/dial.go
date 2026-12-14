package remote

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	requestTimeout = time.Minute
	ConnectTimeout = 10 * time.Second
)

func ValidHost(host string) error {
	if host == "" || len(host) > 253 || strings.HasPrefix(host, "-") || strings.HasPrefix(host, ".") {
		return fmt.Errorf("remote: %q is not a host name", host)
	}
	for _, r := range host {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return fmt.Errorf("remote: %q is not a host name", host)
		}
	}
	return nil
}

type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

type Dialer interface {
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
}

func Dial(host string) (*Client, error) {
	return DialVia(host, (&net.Dialer{Timeout: ConnectTimeout}).DialContext)
}

func DialVia(host string, dial DialFunc) (*Client, error) {
	if err := ValidHost(host); err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dial
	return NewClient("http://"+host, &http.Client{Timeout: requestTimeout, Transport: transport}), nil
}
