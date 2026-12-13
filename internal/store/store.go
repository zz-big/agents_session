package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"asx/internal/model"
)

var ErrNotFound = errors.New("store: not found")

var ErrInvalidCursor = errors.New("store: invalid cursor")

const (
	DefaultPageSize  = 100
	MaxPageSize      = 1000
	MaxItemPageBytes = 4 << 20
)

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

type Writer interface {
	Apply(ctx context.Context, state SourceState, batch model.Batch) error
	Replace(ctx context.Context, state SourceState, batch model.Batch) error
	ResetSource(ctx context.Context, ref model.SourceRef) error
	MarkSourceError(ctx context.Context, ref model.SourceRef, msg string) error
}

type Reader interface {
	SourceState(ctx context.Context, ref model.SourceRef) (SourceState, bool, error)
	ListSources(ctx context.Context) ([]SourceState, error)
	Counts(ctx context.Context) (Counts, error)
	SourceErrors(ctx context.Context, limit int) ([]SourceError, error)

	ListSessions(ctx context.Context, q SessionQuery) (SessionPage, error)
	GetSession(ctx context.Context, key model.SessionKey) (SessionDetail, error)
	ListItems(ctx context.Context, q ItemQuery) (ItemPage, error)
	GetAttachment(ctx context.Context, key AttachmentKey) (model.Attachment, error)
	Search(ctx context.Context, q SearchQuery) (SearchPage, error)
	Stats(ctx context.Context, q StatsQuery) ([]StatsRow, error)
	Diagnostics(ctx context.Context, limit int) ([]model.Diagnostic, error)
}

type Counts struct {
	Sources           int
	SourcesWithErrors int
	Sessions          int
	Diagnostics       int
}

type SourceError struct {
	Ref   model.SourceRef
	Error string
}

type SessionFilter struct {
	Agents   []model.Agent
	RepoID   *string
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

type Scope string

const (
	ScopeMine    Scope = "mine"
	ScopeDevices Scope = "devices"
	ScopeTeam    Scope = "team"
	ScopeOrg     Scope = "org"
)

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

type SessionDetail struct {
	Session model.Session
	Title   *string
	Turns   []model.Turn
	Usage   []model.Usage
}

type ItemQuery struct {
	Session  model.SessionKey
	FromTurn int
	Kinds    []model.ItemKind
	Limit    int
	Cursor   string
}

type ItemPage struct {
	Items       []model.Item
	ToolCalls   []model.ToolCall
	Attachments []AttachmentRef
	Next        string
}

type AttachmentKey struct {
	Session model.SessionKey
	TurnSeq int
	ItemSeq int
	Index   int
}

type AttachmentRef struct {
	Key       AttachmentKey
	Kind      model.AttachmentKind
	Name      *string
	MediaType string
	Bytes     int64
	Stored    bool
}

func KeyOf(v model.Attachment) AttachmentKey {
	return AttachmentKey{Session: v.Session, TurnSeq: v.TurnSeq, ItemSeq: v.ItemSeq, Index: v.Index}
}

func RefOf(v model.Attachment) AttachmentRef {
	return AttachmentRef{Key: KeyOf(v), Kind: v.Kind, Name: v.Name, MediaType: v.MediaType, Bytes: v.Bytes, Stored: v.Data != nil}
}

type SearchField string

const (
	FieldUserInput SearchField = "user_input"
	FieldTitle     SearchField = "title"
	FieldAssistant SearchField = "assistant"
	FieldReasoning SearchField = "reasoning"
	FieldTool      SearchField = "tool"
)

var DefaultSearchFields = []SearchField{FieldUserInput, FieldTitle, FieldAssistant}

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

const ToolResultIndexBytes = 2 << 10

const SnippetRunes = 120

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
	SortTime      SearchSort = "time"
	SortRelevance SearchSort = "relevance"
)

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
	GroupRepo  StatsGroup = "repo"
	GroupDay   StatsGroup = "day"
)

type StatsQuery struct {
	GroupBy  StatsGroup
	Filter   SessionFilter
	Location *time.Location
}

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
