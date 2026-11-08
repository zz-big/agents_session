// Package store defines local storage. The behavior contract is executable:
// storetest.Run; memstore is the reference implementation.
package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"asx/internal/model"
)

// ErrNotFound is wrapped by reads of a missing record.
var ErrNotFound = errors.New("store: not found")

// ErrInvalidCursor is wrapped when a cursor is malformed or was issued for a
// different query.
var ErrInvalidCursor = errors.New("store: invalid cursor")

// Reads whose size grows with captured content (sessions, items, search hits)
// are paged so that no single call is unbounded. A Limit <= 0
// means DefaultPageSize; a larger Limit is capped at MaxPageSize. Item pages
// also stop before their texts would exceed MaxItemPageBytes; a page always
// holds at least one item, so one oversized item still makes progress.
const (
	DefaultPageSize  = 100
	MaxPageSize      = 1000
	MaxItemPageBytes = 4 << 20
)

// PageSize applies the Limit rules above.
func PageSize(limit int) int {
	if limit <= 0 {
		return DefaultPageSize
	}
	return min(limit, MaxPageSize)
}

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
	// ListSources returns full states, cursors included; it is for capture.
	// Status displays use Counts and SourceErrors, which read no cursors.
	ListSources(ctx context.Context) ([]SourceState, error)
	Counts(ctx context.Context) (Counts, error)
	// SourceErrors: sources whose last parse failed, by path then agent;
	// limit <= 0 = all. Not paged, for the same reason as Diagnostics.
	SourceErrors(ctx context.Context, limit int) ([]SourceError, error)

	ListSessions(ctx context.Context, q SessionQuery) (SessionPage, error)
	// GetSession returns the session without its item contents; read those
	// with ListItems.
	GetSession(ctx context.Context, key model.SessionKey) (SessionDetail, error)
	ListItems(ctx context.Context, q ItemQuery) (ItemPage, error)
	Search(ctx context.Context, q SearchQuery) (SearchPage, error)
	Stats(ctx context.Context, q StatsQuery) ([]StatsRow, error)
	// Diagnostics: newest first, then by source path and key; limit <= 0 = all.
	// Not paged: it grows with distinct problems in agent files, not content.
	Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error)
}

// Counts summarizes the store for status displays.
type Counts struct {
	Sources           int
	SourcesWithErrors int
	Sessions          int
	Diagnostics       int
}

// SourceError is a source whose last parse failed. It carries no cursor or
// fingerprint, so listing errors never reads resume state.
type SourceError struct {
	Ref   model.SourceRef
	Error string
}

// SessionFilter matches on LastActiveAt: Since inclusive, Until exclusive;
// a session with unknown LastActiveAt never matches a time bound. Empty or nil
// fields match all. Models matches a session if any of its turns used one of
// them. Subagent: nil = all, false = main sessions only, true = subagents only.
//
// Owners, Teams and Scope are evaluated by the server, which derives them from
// authenticated identity and sharing records; local stores ignore them.
type SessionFilter struct {
	Agents []model.Agent
	RepoID *string
	// CwdUnder matches a cleaned absolute path or its descendants, case-sensitive.
	// Unknown cwd never matches; / matches every known cwd.
	CwdUnder *string
	Branch   *string
	Models   []string
	Subagent *bool
	Since    *time.Time
	Until    *time.Time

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

// Paging (SessionQuery, SearchQuery, ItemQuery): Limit follows PageSize;
// Cursor is empty for the first page, then the previous page's Next, which is
// empty on the last page. A cursor marks a position in the order, not an
// offset: records written between pages that sort before it are not returned
// and none is returned twice. A cursor is valid only for the query that issued
// it (Limit may change); anything else is ErrInvalidCursor.

// SessionQuery lists sessions ordered by LastActiveAt descending, unknown
// last, then by agent and native ID ascending.
type SessionQuery struct {
	Filter SessionFilter
	Limit  int
	Cursor string
}

type SessionPage struct {
	Sessions []SessionSummary
	Next     string
}

type SessionSummary struct {
	Session   model.Session
	Title     *string
	TurnCount int
}

// SessionDetail holds everything but item contents, which can be large (one
// session may hold tens of megabytes of text); it is bounded by the number of
// turns and usage rows. Turns are ordered by Seq; usage by turn, then key.
type SessionDetail struct {
	Session model.Session
	Title   *string
	Turns   []model.Turn
	Usage   []model.Usage
}

// ItemQuery reads one session's items ordered by turn, then item seq,
// starting at the first item of turn FromTurn.
type ItemQuery struct {
	Session  model.SessionKey
	FromTurn int
	// Kinds limits items before paging; nil or empty means all. ToolCalls
	// then contains only metadata keyed by returned items.
	Kinds  []model.ItemKind
	Limit  int
	Cursor string
}

// ItemPage covers a span of (turn, item seq) positions: from just after the
// cursor (or FromTurn) through its last item, or to the end on the last page.
// ToolCalls are the tool calls keyed within that span, so paging through a
// session returns each item and tool call exactly once.
type ItemPage struct {
	Items     []model.Item
	ToolCalls []model.ToolCall
	Next      string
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

// ToolResultIndexBytes bounds how much of a tool result search matches: tool
// output is most of the text and rarely what people search for. Reads still
// return the full text.
const ToolResultIndexBytes = 2 << 10

// SnippetRunes is the width of SearchHit.Snippet.
const SnippetRunes = 120

// SearchableText is the part of v's text that search matches, and whether v
// is searchable at all.
func SearchableText(v model.Item) (string, bool) {
	if FieldOf(v.Kind) == "" || v.Text == nil {
		return "", false
	}
	text := *v.Text
	if v.Kind == model.ItemToolResult && len(text) > ToolResultIndexBytes {
		text = strings.ToValidUTF8(text[:ToolResultIndexBytes], "")
	}
	return text, true
}

// KindsOf is the inverse of FieldOf.
func KindsOf(f SearchField) []model.ItemKind {
	var out []model.ItemKind
	for _, k := range model.ItemKinds {
		if FieldOf(k) == f {
			out = append(out, k)
		}
	}
	return out
}

type SearchSort string

const (
	// SortTime (the default) orders hits by their session as in SessionFilter,
	// then the title hit first, then by turn and item.
	SortTime SearchSort = "time"
	// SortRelevance returns the same hits in an implementation-defined order.
	// Relevance can change as the store changes, so across pages the
	// no-repeat guarantee holds only while the ranking of seen hits does not.
	SortRelevance SearchSort = "relevance"
)

// SearchQuery matches Text with textindex semantics (shared tokenizer, AND of
// groups). Text without tokens returns no hits. Paged as described above.
type SearchQuery struct {
	Text   string
	Fields []SearchField
	Filter SessionFilter
	Sort   SearchSort
	Limit  int
	Cursor string
}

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

// StatsQuery aggregates over the turns of sessions matching Filter. Location is the time zone for GroupDay; nil = UTC.
type StatsQuery struct {
	GroupBy  StatsGroup
	Filter   SessionFilter
	Location *time.Location
}

// StatsRow is one group, ordered by Key; Key "" means the grouping value is
// unknown. Sessions counts distinct sessions among the group's turns. Tokens
// and cost are sums over the usage rows of those turns. Each Unknown* counts
// the turns with no usage row carrying that value, per field: a turn with
// output but no input tokens is unknown for input only. Unknown values are
// never summed, so a sum is complete only when its unknown count is 0.
type StatsRow struct {
	Key                 string
	Sessions            int
	Turns               int
	InputTokens         int64
	OutputTokens        int64
	CostUSD             float64
	UnknownInputTokens  int
	UnknownOutputTokens int
	UnknownCost         int
}
