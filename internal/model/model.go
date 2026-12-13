package model

import "time"

type Agent string

type SourceRef struct {
	Agent Agent
	Path  string
}

type Fingerprint struct {
	Size    int64
	ModTime time.Time
}

type Cursor []byte

type SessionKey struct {
	Agent    Agent
	NativeID string
}

type Session struct {
	Key          SessionKey
	ParentID     *string
	Cwd          *string
	Repo         *string
	RepoID       *string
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

var ItemKinds = []ItemKind{ItemUserMessage, ItemAssistantMessage, ItemReasoning, ItemToolCall, ItemToolResult, ItemCompaction}

type Item struct {
	Session SessionKey
	TurnSeq int
	Seq     int
	Kind    ItemKind
	Text    *string
	Bytes   int64
	At      *time.Time
}

type AttachmentKind string

const (
	AttachmentImage    AttachmentKind = "image"
	AttachmentDocument AttachmentKind = "document"
	AttachmentFile     AttachmentKind = "file"
)

const MaxAttachmentBytes = 5 << 20

type Attachment struct {
	Session   SessionKey
	TurnSeq   int
	ItemSeq   int
	Index     int
	Kind      AttachmentKind
	Name      *string
	MediaType string
	Bytes     int64
	Data      []byte
}

type ToolCall struct {
	Session       SessionKey
	TurnSeq       int
	ItemSeq       int
	NativeID      *string
	Name          string
	ArgSummary    *string
	ResultItemSeq *int
	OK            *bool
	Duration      *time.Duration
}

type Usage struct {
	Session      SessionKey
	TurnSeq      int
	Key          string
	InputTokens  *int64
	OutputTokens *int64
	CacheRead    *int64
	CacheWrite   *int64
	CostUSD      *float64
}

type DiagnosticCode string

const (
	DiagnosticBadRecord             DiagnosticCode = "bad_record"
	DiagnosticUnknownRecord         DiagnosticCode = "unknown_record"
	DiagnosticBadAttachment         DiagnosticCode = "bad_attachment"
	DiagnosticUnsupportedAttachment DiagnosticCode = "unsupported_attachment"
	DiagnosticIdentityConflict      DiagnosticCode = "identity_conflict"
)

var DiagnosticCodes = []DiagnosticCode{
	DiagnosticBadRecord, DiagnosticUnknownRecord, DiagnosticBadAttachment,
	DiagnosticUnsupportedAttachment, DiagnosticIdentityConflict,
}

type Diagnostic struct {
	Source  SourceRef
	Key     string
	Code    DiagnosticCode
	Message string
	At      time.Time
}

type SessionTitle struct {
	Session   SessionKey
	Title     string
	UpdatedAt *time.Time
}

type Batch struct {
	Sessions    []Session
	Turns       []Turn
	Items       []Item
	ToolCalls   []ToolCall
	Usage       []Usage
	Titles      []SessionTitle
	Attachments []Attachment
	Diagnostics []Diagnostic
}
