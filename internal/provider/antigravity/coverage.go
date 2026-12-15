package antigravity

import "asx/internal/provider"

var coverage = provider.Coverage{
	provider.SessionCwd:      provider.Captured,
	provider.SessionBranch:   provider.Missing,
	provider.SessionRepo:     provider.Missing,
	provider.SessionVersion:  provider.Absent,
	provider.SessionTitle:    provider.Captured,
	provider.SessionParent:   provider.Captured,
	provider.TurnNativeID:    provider.Absent,
	provider.TurnModel:       provider.Captured,
	provider.TurnEndedAt:     provider.Captured,
	provider.TurnInterrupted: provider.Missing,
	provider.TurnError:       provider.Missing,
	provider.ItemReasoning:   provider.Captured,
	provider.ItemToolCall:    provider.Captured,
	provider.ItemCompaction:  provider.Captured,
	provider.ToolArgs:        provider.Captured,
	provider.ToolResult:      provider.Captured,
	provider.ToolOK:          provider.Captured,
	provider.ToolDuration:    provider.Missing,
	provider.UsageTokens:     provider.Captured,
	provider.UsageCacheRead:  provider.Captured,
	provider.UsageCacheWrite: provider.Absent,
	provider.AttachImage:     provider.Captured,
	provider.AttachDocument:  provider.Missing,
	provider.AttachFile:      provider.Missing,
}
