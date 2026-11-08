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
	Search(ctx context.Context, q SearchQuery) (SearchPage, error)
	Stats(ctx context.Context, q StatsQuery) ([]StatsRow, error)
	// Diagnostics: newest first, then by source path and key; limit <= 0 = all.
	Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error)
}

// SessionFilter matches on LastActiveAt: Since inclusive, Until exclusive;
// a session with unknown LastActiveAt never matches a time bound. Empty or nil
// fields match all. Models matches a session if any of its turns used one of
// them. Subagent: nil = all, false = main sessions only, true = subagents only.
// Limit <= 0 means no limit. Results are ordered by LastActiveAt descending,
// unknown last, then by agent and native ID ascending.
//
// Owners, Teams and Scope are evaluated by the server, which derives them from
// authenticated identity and sharing records; local stores ignore them.
type SessionFilter struct {
	Agents   []model.Agent
	RepoID   *string
	Branch   *string
	Models   []string
	Subagent *bool
	Since    *time.Time
	Until    *time.Time
	Limit    int
	Offset   int

	Owners []string
	Teams  []string
	Scope  Scope
}

// Scope is how widely a search reaches; see docs/search.md.
type Scope string

const (
	ScopeMine    Scope = "mine"
	ScopeDevices Scope = "devices"
	ScopeTeam    Scope = "team"
	ScopeOrg     Scope = "org"
)

type SessionSummary struct {
	Session   model.Session
	Title     *string
	TurnCount int
}

type SessionDetail struct {
	Session   model.Session
	Title     *string
	Turns     []model.Turn
	Items     []model.Item
	ToolCalls []model.ToolCall
	Usage     []model.Usage
}

// SearchField is the kind of text a hit came from.
type SearchField string

const (
	FieldUserInput SearchField = "user_input"
	FieldTitle     SearchField = "title"
	FieldAssistant SearchField = "assistant"
	FieldReasoning SearchField = "reasoning"
	FieldTool      SearchField = "tool"
)

// DefaultSearchFields are searched when SearchQuery.Fields is empty.
var DefaultSearchFields = []SearchField{FieldUserInput, FieldTitle, FieldAssistant}

// FieldOf maps an item kind to its search field; "" means not searchable.
func FieldOf(k model.ItemKind) SearchField {
	switch k {
	case model.ItemUserMessage:
		return FieldUserInput
	case model.ItemAssistantMessage:
		return FieldAssistant
	case model.ItemReasoning:
		return FieldReasoning
	case model.ItemToolCall, model.ItemToolResult:
		return FieldTool
	}
	return ""
}

type SearchSort string

const (
	// SortTime (the default) orders hits by their session as in SessionFilter,
	// then the title hit first, then by turn and item.
	SortTime SearchSort = "time"
	// SortRelevance returns the same hits in an implementation-defined order.
	SortRelevance SearchSort = "relevance"
)

// SearchQuery matches Text with textindex semantics (shared tokenizer, AND of
// groups). Text without tokens returns no hits. Filter.Limit and Filter.Offset
// are ignored; page with Limit (<= 0 = all) and Cursor from SearchPage.Next.
type SearchQuery struct {
	Text   string
	Fields []SearchField
	Filter SessionFilter
	Sort   SearchSort
	Limit  int
	Cursor string
}

// SearchPage.Next is empty on the last page. An invalid Cursor is an error.
type SearchPage struct {
	Hits []SearchHit
	Next string
}

// SearchHit is one matching title or item. TurnSeq and ItemSeq are nil for
// title hits. Snippet comes from the original text.
type SearchHit struct {
	Session model.SessionKey
	Field   SearchField
	TurnSeq *int
	ItemSeq *int
	Snippet string
}

type StatsGroup string

const (
	GroupAgent StatsGroup = "agent"
	GroupModel StatsGroup = "model"
	GroupRepo  StatsGroup = "repo" // by RepoID
	GroupDay   StatsGroup = "day"  // by turn start date in StatsQuery.Location
)

// StatsQuery aggregates over the turns of sessions matching Filter
// (Limit/Offset ignored). Location is the time zone for GroupDay; nil = UTC.
type StatsQuery struct {
	GroupBy  StatsGroup
	Filter   SessionFilter
	Location *time.Location
}

// StatsRow is one group, ordered by Key; Key "" means the grouping value is
// unknown. Sessions counts distinct sessions among the group's turns. Tokens
// and cost are sums over the usage rows of those turns. UnknownTokens counts
// turns with no usage row carrying input or output tokens; UnknownCost counts
// turns with no usage row carrying a cost. Unknown values are never summed.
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
