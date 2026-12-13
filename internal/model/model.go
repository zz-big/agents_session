// Package model is the unified data model shared by all layers.
// A nil pointer field means "unknown".
package model

import "time"

type Agent string

// SourceRef is one raw source: a JSONL file, or a SQLite file (OpenCode).
type SourceRef struct {
	Agent Agent
	Path  string // absolute path
}

// Fingerprint detects change only; rewrites are detected by the provider.
type Fingerprint struct {
	Size    int64
	ModTime time.Time
}

// Cursor is a provider-private read position; nil = from the start.
type Cursor []byte

type SessionKey struct {
	Agent    Agent
	NativeID string
}

type Session struct {
	Key          SessionKey
	ParentID     *string // parent session's native ID, for subagents
	Cwd          *string
	Repo         *string // remote URL as recorded by the agent
	RepoID       *string // repoid.Canonical(Repo), set by capture before writing; providers leave it nil. The identity used for filters and permissions
	Branch       *string
	AgentVersion *string
	StartedAt    *time.Time
	LastActiveAt *time.Time
}

type TurnEnd string

const (
	TurnOpen        TurnEnd = "open"
	TurnCompleted   TurnEnd = "completed"
	TurnInterrupted TurnEnd = "interrupted"
	TurnError       TurnEnd = "error"
	TurnUnknown     TurnEnd = "unknown"
)

type Turn struct {
	Session   SessionKey
	Seq       int
	NativeID  *string
	StartedAt *time.Time
	EndedAt   *time.Time
	End       TurnEnd
	Model     *string
}

type ItemKind string

const (
	ItemUserMessage      ItemKind = "user_message"
	ItemAssistantMessage ItemKind = "assistant_message"
	ItemReasoning        ItemKind = "reasoning"
	ItemToolCall         ItemKind = "tool_call"
	ItemToolResult       ItemKind = "tool_result"
	ItemCompaction       ItemKind = "compaction"
)

// ItemKinds lists every kind above.
var ItemKinds = []ItemKind{ItemUserMessage, ItemAssistantMessage, ItemReasoning, ItemToolCall, ItemToolResult, ItemCompaction}

type Item struct {
	Session SessionKey
	TurnSeq int
	Seq     int
	Kind    ItemKind
	Text    *string // nil for encrypted reasoning
	Bytes   int64   // raw length, including encrypted parts
	At      *time.Time
}

// ToolCall is keyed by the item that made the call. Its result is linked
// explicitly, never inferred from item order: parallel calls can return out
// of order. The result is in the same turn; until it is seen, ResultItemSeq
// and OK are nil and the call is re-emitted complete once it arrives.
type ToolCall struct {
	Session       SessionKey
	TurnSeq       int
	ItemSeq       int
	NativeID      *string // agent's call ID, e.g. Claude tool_use id
	Name          string
	ArgSummary    *string
	ResultItemSeq *int // item holding the result
	OK            *bool
	Duration      *time.Duration
}

// Usage is one row per model response, keyed by Key; totals are sums.
type Usage struct {
	Session      SessionKey
	TurnSeq      int
	Key          string // stable within the session, e.g. Claude message.id
	InputTokens  *int64
	OutputTokens *int64
	CacheRead    *int64
	CacheWrite   *int64
	CostUSD      *float64
}

// Diagnostic is a skipped bad record, identified by (Source, Key).
type Diagnostic struct {
	Source  SourceRef
	Key     string // stable within the source, e.g. byte offset
	Message string
	At      time.Time
}

// SessionTitle is a session's display name, kept apart from Session because
// an agent may store titles outside the session file (Codex keeps them in
// session_index.jsonl) and each source replaces only its own records. One
// title per session; the latest write wins and its source owns it.
type SessionTitle struct {
	Session   SessionKey
	Title     string
	UpdatedAt *time.Time
}

// Batch is written in one transaction; each record replaces the stored one
// with the same key, so re-emitted records must be complete.
type Batch struct {
	Sessions    []Session
	Turns       []Turn
	Items       []Item
	ToolCalls   []ToolCall
	Usage       []Usage
	Titles      []SessionTitle
	Diagnostics []Diagnostic
}
