// Package store defines local storage. The behavior contract is executable:
// storetest.Run; memstore is the reference implementation.
package store

import (
	"context"
	"errors"
	"time"

	"asx/internal/model"
)

// ErrNotFound is wrapped by reads of a missing record.
var ErrNotFound = errors.New("store: not found")

type Store interface {
	Reader
	Writer
	Close() error
}

type SourceState struct {
	Ref           model.SourceRef
	Fingerprint   model.Fingerprint
	Cursor        model.Cursor
	ParserVersion int
	LastError     *string
}

// Writer is used only by the capture engine. Implementations neither retain
// nor return references to caller data, and write nothing if ctx is done.
type Writer interface {
	// Apply writes batch and state in one transaction and clears the error.
	Apply(ctx context.Context, state SourceState, batch model.Batch) error
	// ResetSource deletes everything the source produced, and its state.
	ResetSource(ctx context.Context, ref model.SourceRef) error
	// MarkSourceError keeps cursor and fingerprint.
	MarkSourceError(ctx context.Context, ref model.SourceRef, msg string) error
}

type Reader interface {
	SourceState(ctx context.Context, ref model.SourceRef) (SourceState, bool, error)
	ListSources(ctx context.Context) ([]SourceState, error)

	ListSessions(ctx context.Context, f SessionFilter) ([]SessionSummary, error)
	GetSession(ctx context.Context, key model.SessionKey) (SessionDetail, error)
	Search(ctx context.Context, q SearchQuery) ([]SearchHit, error)
	Stats(ctx context.Context, q StatsQuery) ([]StatsRow, error)
	// Diagnostics: newest first, then by source path and key; limit <= 0 = all.
	Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error)
}

// SessionFilter matches on LastActiveAt: Since inclusive, Until exclusive;
// a session with unknown LastActiveAt never matches a time bound. Empty
// Agents and nil Repo match all. Limit <= 0 means no limit.
// Results are ordered by LastActiveAt descending, unknown last, then by
// agent and native ID ascending.
type SessionFilter struct {
	Agents []model.Agent
	Repo   *string
	Since  *time.Time
	Until  *time.Time
	Limit  int
	Offset int
}

type SessionSummary struct {
	Session   model.Session
	TurnCount int
}

type SessionDetail struct {
	Session   model.Session
	Turns     []model.Turn
	Items     []model.Item
	ToolCalls []model.ToolCall
	Usage     []model.Usage
}

// SearchQuery: Text under 3 characters returns no hits.
type SearchQuery struct {
	Text   string
	Filter SessionFilter
}

type SearchHit struct {
	Session model.SessionKey
	TurnSeq int
	ItemSeq int
	Snippet string
}

type StatsGroup string

const (
	GroupAgent StatsGroup = "agent"
	GroupModel StatsGroup = "model"
	GroupRepo  StatsGroup = "repo"
	GroupDay   StatsGroup = "day"
)

type StatsQuery struct {
	GroupBy StatsGroup
	Filter  SessionFilter
}

// StatsRow: Unknown* count turns missing the field, excluded from sums.
type StatsRow struct {
	Key           string
	Sessions      int
	Turns         int
	InputTokens   int64
	OutputTokens  int64
	CostUSD       float64
	UnknownTokens int
	UnknownCost   int
}
