package claudecode

import "asx/internal/provider"

var coverage = provider.Coverage{
	provider.SessionCwd:      provider.Captured,
	provider.SessionBranch:   provider.Captured,
	provider.SessionRepo:     provider.Absent,
	provider.SessionVersion:  provider.Captured,
	provider.SessionTitle:    provider.Captured,
	provider.SessionParent:   provider.Captured,
	provider.TurnNativeID:    provider.Captured,
	provider.TurnModel:       provider.Captured,
	provider.TurnEndedAt:     provider.Captured,
	provider.TurnInterrupted: provider.Captured,
	provider.TurnError:       provider.Absent,
	provider.ItemReasoning:   provider.Captured,
	provider.ItemToolCall:    provider.Captured,
	provider.ItemCompaction:  provider.Captured,
	provider.ToolArgs:        provider.Captured,
	provider.ToolResult:      provider.Captured,
	provider.ToolOK:          provider.Captured,
	provider.ToolDuration:    provider.Missing,
	provider.UsageTokens:     provider.Captured,
	provider.UsageCacheRead:  provider.Captured,
	provider.UsageCacheWrite: provider.Captured,
	provider.UsageCost:       provider.Missing,
	provider.AttachImage:     provider.Captured,
	provider.AttachDocument:  provider.Captured,
	provider.AttachFile:      provider.Missing,
}
