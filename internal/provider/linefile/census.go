package linefile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"

	"asx/internal/model"
	"asx/internal/provider"
)

type Census struct {
	Sources     int            `json:"sources"`
	Lines       int            `json:"lines"`
	Undecodable int            `json:"undecodable"`
	Handled     map[string]int `json:"handled"`
	Ignored     map[string]int `json:"ignored"`
	Gaps        map[string]int `json:"gaps"`
	Unknown     map[string]int `json:"unknown"`
	Versions    map[string]int `json:"versions"`
}

func NewCensus() *Census {
	return &Census{Handled: map[string]int{}, Ignored: map[string]int{}, Gaps: map[string]int{}, Unknown: map[string]int{}, Versions: map[string]int{}}
}

func (c *Census) add(o *Census) {
	c.Sources += o.Sources
	c.Lines += o.Lines
	c.Undecodable += o.Undecodable
	for _, m := range []struct{ into, from map[string]int }{
		{c.Handled, o.Handled}, {c.Ignored, o.Ignored}, {c.Gaps, o.Gaps}, {c.Unknown, o.Unknown}, {c.Versions, o.Versions},
	} {
		for name, n := range m.from {
			m.into[name] += n
		}
	}
}

func CountUnits(ctx context.Context, units []provider.Unit, catalogFor func(model.SourceRef) (Catalog, Decoder, bool), into *Census) error {
	counted := make([]*Census, len(units))
	errs := make([]error, len(units))
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i, u := range units {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					errs[i] = fmt.Errorf("counting %s panicked: %v: %w", u.Ref.Path, r, provider.ErrBroken)
				}
				<-slots
			}()
			counted[i] = NewCensus()
			if catalog, dec, ok := catalogFor(u.Ref); ok {
				errs[i] = catalog.count(ctx, u.Ref.Path, dec, counted[i])
			}
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	for _, c := range counted {
		into.add(c)
	}
	return nil
}

func (c Catalog) Tally(kind string, line []byte, into *Census) {
	into.Lines++
	for _, unknown := range c.Unknown(kind, line) {
		into.Unknown[unknown]++
	}
	if kind == c.Version.Kind {
		eachValue(bytes.TrimSpace(line), []pathTail{{c.Version.Path, c.Version.Path}}, func(_, version string) { into.Versions[version]++ })
	}
	switch role, _ := c.Role(kind); role {
	case Handled:
		into.Handled[kind]++
	case Ignored:
		into.Ignored[kind]++
	case Gap:
		into.Gaps[kind]++
	}
}

func (c Catalog) count(ctx context.Context, path string, dec Decoder, into *Census) error {
	into.Sources++
	var pos Position
	for {
		res, err := Read(ctx, path, pos, 64<<20, dec, func(_ int64, line []byte) {
			if len(line) == 0 || line[len(line)-1] != '\n' {
				return
			}
			kind, ok := c.Kind(line)
			if !ok {
				into.Lines++
				into.Undecodable++
				return
			}
			c.Tally(kind, line, into)
		})
		if err != nil {
			return err
		}
		if res.Reset {
			return fmt.Errorf("linefile: %s changed while counting", path)
		}
		if !res.More {
			return nil
		}
		pos = res.Next
	}
}
