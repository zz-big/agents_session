package linefile

import (
	"context"
	"fmt"
)

type Census struct {
	Sources     int            `json:"sources"`
	Lines       int            `json:"lines"`
	Undecodable int            `json:"undecodable"`
	Handled     map[string]int `json:"handled"`
	Ignored     map[string]int `json:"ignored"`
	Unknown     map[string]int `json:"unknown"`
}

func NewCensus() *Census {
	return &Census{Handled: map[string]int{}, Ignored: map[string]int{}, Unknown: map[string]int{}}
}

func (c Catalog) Count(ctx context.Context, path string, dec Decoder, into *Census) error {
	into.Sources++
	var pos Position
	for {
		res, err := Read(ctx, path, pos, 64<<20, dec, func(_ int64, line []byte) {
			if len(line) == 0 || line[len(line)-1] != '\n' {
				return
			}
			into.Lines++
			kind, ok := c.Kind(line)
			if !ok {
				into.Undecodable++
				return
			}
			switch role, _ := c.Role(kind); role {
			case Handled:
				into.Handled[kind]++
			case Ignored:
				into.Ignored[kind]++
			default:
				into.Unknown[kind]++
			}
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
