package remote

import (
	"io/fs"
	"testing"
	"time"
)

func TestTheLocalZoneIsNamedFromTZOrTheLocaltimeLinkAndIsUTCWithoutEither(t *testing.T) {
	noTZ := func(string) (string, bool) { return "", false }
	for _, c := range []struct {
		name      string
		lookupEnv func(string) (string, bool)
		readlink  func(string) (string, error)
		want      string
	}{
		{"TZ set", func(string) (string, bool) { return ":Europe/Berlin", true }, nil, "Europe/Berlin"},
		{"TZ empty", func(string) (string, bool) { return "", true }, nil, "UTC"},
		{"localtime link", noTZ, func(string) (string, error) { return "/var/db/timezone/zoneinfo/Asia/Tokyo", nil }, "Asia/Tokyo"},
		{"no localtime", noTZ, func(string) (string, error) { return "", fs.ErrNotExist }, "UTC"},
	} {
		got, err := zoneNameFrom(time.Local, c.lookupEnv, c.readlink)
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}
