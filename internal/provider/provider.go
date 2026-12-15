package provider

import (
	"context"
	"errors"
	"time"

	"asx/internal/model"
)

var ErrBroken = errors.New("provider: source broken")

type Provider interface {
	Info() Info
	Detect(ctx context.Context) (Detection, error)
	Inventory(ctx context.Context) (Inventory, error)
	Route(path string) Route
	Stat(ctx context.Context, ref model.SourceRef) (Unit, error)
	Identify(ctx context.Context, ref model.SourceRef) (SourceProject, error)
	Parse(ctx context.Context, ref model.SourceRef, cursor model.Cursor, lim Limits) (ParseResult, error)
}

type Mode uint8

const (
	Incremental Mode = iota + 1
	Replace
	Annotation
)

func (m Mode) Valid() bool { return m >= Incremental && m <= Annotation }

func (m Mode) Session() bool { return m == Incremental || m == Replace }

type Unit struct {
	Ref         model.SourceRef
	Mode        Mode
	Fingerprint model.Fingerprint
	Modified    time.Time
}

type Inventory struct {
	Units []Unit
	Watch []string
}

type Route struct {
	Refs   []model.SourceRef
	Rescan bool
}

type Info struct {
	Agent         model.Agent
	DisplayName   string
	ParserVersion int
	Verified      string
	Coverage      Coverage
	SkillDir      string
}

type Limits struct {
	MaxBytes int64
}

type ParseResult struct {
	Batch model.Batch
	Next  model.Cursor
	More  bool
	Reset bool
}

type Detection struct {
	Installed bool
	DataDir   string
}
