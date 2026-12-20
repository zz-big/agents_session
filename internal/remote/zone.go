package remote

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"asx/internal/store"
)

type statsQuery struct {
	GroupBy store.StatsGroup
	Filter  store.SessionFilter
	Zone    string
	Offset  *int
}

func statsQueryOf(q store.StatsQuery) (statsQuery, error) {
	w := statsQuery{GroupBy: q.GroupBy, Filter: q.Filter}
	if q.Location == nil {
		return w, nil
	}
	zone, err := zoneName(q.Location)
	if err != nil {
		return statsQuery{}, err
	}
	if zone == "" {
		w.Zone = "Local"
		_, offset := time.Now().In(q.Location).Zone()
		w.Offset = &offset
		return w, nil
	}
	w.Zone = zone
	if _, err := time.LoadLocation(zone); err != nil {
		_, offset := time.Now().In(q.Location).Zone()
		w.Offset = &offset
	}
	return w, nil
}

func (w statsQuery) query() (store.StatsQuery, error) {
	q := store.StatsQuery{GroupBy: w.GroupBy, Filter: w.Filter}
	if w.Zone == "" {
		return q, nil
	}
	if w.Offset != nil {
		q.Location = time.FixedZone(w.Zone, *w.Offset)
		return q, nil
	}
	loc, err := time.LoadLocation(w.Zone)
	if err != nil {
		return store.StatsQuery{}, fmt.Errorf("time zone %q: %w", w.Zone, err)
	}
	q.Location = loc
	return q, nil
}

func zoneName(loc *time.Location) (string, error) {
	return zoneNameFrom(loc, os.LookupEnv, os.Readlink)
}

func zoneNameFrom(loc *time.Location, lookupEnv func(string) (string, bool), readlink func(string) (string, error)) (string, error) {
	if loc != time.Local {
		return loc.String(), nil
	}
	if runtime.GOOS == "windows" {
		return "", nil
	}
	if tz, ok := lookupEnv("TZ"); ok {
		if tz == "" {
			return "UTC", nil
		}
		return strings.TrimPrefix(tz, ":"), nil
	}
	target, err := readlink("/etc/localtime")
	if errors.Is(err, fs.ErrNotExist) {
		return "UTC", nil
	}
	if errors.Is(err, syscall.EINVAL) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("remote: local time zone: %w", err)
	}
	_, name, ok := strings.Cut(filepath.ToSlash(target), "zoneinfo/")
	if !ok {
		return "", nil
	}
	return name, nil
}
