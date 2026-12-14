package remote

import (
	"errors"
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"
)

func TestUnreachableHostsAreToldApartByCause(t *testing.T) {
	dial := func(err error) error {
		return &url.Error{Op: "Post", URL: "http://h/v1/store/Counts", Err: &net.OpError{Op: "dial", Net: "tcp", Err: err}}
	}
	for name, c := range map[string]struct {
		err  error
		want Reason
	}{
		"unknown name": {&url.Error{Op: "Post", Err: &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "h", IsNotFound: true}}}, NotFound},
		"refused":      {dial(os.NewSyscallError("connect", syscall.ECONNREFUSED)), NotServing},
		"timed out":    {dial(os.ErrDeadlineExceeded), NoAnswer},
		"other":        {errors.New("tls: weird"), NotFound},
	} {
		got := unreachableOf("h", c.err)
		if got.Reason != c.want || !errors.Is(got, ErrUnreachable) {
			t.Errorf("%s: reason %v, want %v (%v)", name, got.Reason, c.want, got)
		}
	}
}
