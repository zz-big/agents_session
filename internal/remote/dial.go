package remote

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	requestTimeout = time.Minute
	connectTimeout = 10 * time.Second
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

func Dial(host string) (*Client, error) {
	if err := ValidHost(host); err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: connectTimeout}).DialContext
	return NewClient("http://"+host, &http.Client{Timeout: requestTimeout, Transport: transport}), nil
}
