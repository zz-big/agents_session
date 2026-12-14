package kimi

import "asx/internal/provider"

var coverage = provider.Coverage{
	provider.SessionCwd:      provider.Captured,
	provider.SessionBranch:   provider.Absent,
	provider.SessionRepo:     provider.Absent,
	provider.SessionVersion:  provider.Absent,
	provider.SessionTitle:    provider.Captured,
	provider.SessionParent:   provider.Missing,
	provider.TurnNativeID:    provider.Captured,
	provider.TurnModel:       provider.Captured,
	provider.TurnEndedAt:     provider.Captured,
	provider.TurnInterrupted: provider.Captured,
	provider.TurnError:       provider.Missing,
	provider.ItemReasoning:   provider.Captured,
	provider.ItemToolCall:    provider.Captured,
	provider.ItemCompaction:  provider.Missing,
	provider.ToolArgs:        provider.Captured,
	provider.ToolResult:      provider.Captured,
	provider.ToolOK:          provider.Captured,
	provider.ToolDuration:    provider.Missing,
	provider.UsageTokens:     provider.Captured,
	provider.UsageCacheRead:  provider.Captured,
	provider.UsageCacheWrite: provider.Captured,
	provider.UsageCost:       provider.Absent,
	provider.AttachImage:     provider.Captured,
	provider.AttachDocument:  provider.Captured,
	provider.AttachFile:      provider.Captured,
}
