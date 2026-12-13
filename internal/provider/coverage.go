package provider

type Field string

const (
	SessionCwd      Field = "session.cwd"
	SessionBranch   Field = "session.branch"
	SessionRepo     Field = "session.repo"
	SessionVersion  Field = "session.version"
	SessionTitle    Field = "session.title"
	SessionParent   Field = "session.parent"
	TurnNativeID    Field = "turn.native_id"
	TurnModel       Field = "turn.model"
	TurnEndedAt     Field = "turn.ended_at"
	TurnInterrupted Field = "turn.interrupted"
	TurnError       Field = "turn.error"
	ItemReasoning   Field = "item.reasoning"
	ItemToolCall    Field = "item.tool_call"
	ItemCompaction  Field = "item.compaction"
	ToolArgs        Field = "tool.args"
	ToolResult      Field = "tool.result"
	ToolOK          Field = "tool.ok"
	ToolDuration    Field = "tool.duration"
	UsageTokens     Field = "usage.tokens"
	UsageCacheRead  Field = "usage.cache_read"
	UsageCacheWrite Field = "usage.cache_write"
	UsageCost       Field = "usage.cost"
	AttachImage     Field = "attachment.image"
	AttachDocument  Field = "attachment.document"
	AttachFile      Field = "attachment.file"
)

var Fields = []Field{
	SessionCwd, SessionBranch, SessionRepo, SessionVersion, SessionTitle, SessionParent,
	TurnNativeID, TurnModel, TurnEndedAt, TurnInterrupted, TurnError,
	ItemReasoning, ItemToolCall, ItemCompaction,
	ToolArgs, ToolResult, ToolOK, ToolDuration,
	UsageTokens, UsageCacheRead, UsageCacheWrite, UsageCost,
	AttachImage, AttachDocument, AttachFile,
}

type Support uint8

const (
	Absent Support = iota + 1
	Captured
	Missing
)

type Coverage map[Field]Support

func (c Coverage) Captures(f Field) bool { return c[f] == Captured }
