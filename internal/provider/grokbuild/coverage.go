package grokbuild

import "asx/internal/provider"

var coverage = provider.Coverage{
	provider.SessionCwd:      provider.Captured,
	provider.SessionBranch:   provider.Missing,
	provider.SessionRepo:     provider.Absent,
	provider.SessionVersion:  provider.Absent,
	provider.SessionTitle:    provider.Captured,
	provider.SessionParent:   provider.Captured,
	provider.TurnNativeID:    provider.Absent,
	provider.TurnModel:       provider.Absent,
	provider.TurnEndedAt:     provider.Absent,
	provider.TurnInterrupted: provider.Captured,
	provider.TurnError:       provider.Captured,
	provider.ItemReasoning:   provider.Absent,
	provider.ItemToolCall:    provider.Captured,
	provider.ItemCompaction:  provider.Absent,
	provider.ToolArgs:        provider.Captured,
	provider.ToolResult:      provider.Absent,
	provider.ToolOK:          provider.Absent,
	provider.ToolDuration:    provider.Absent,
	provider.UsageTokens:     provider.Absent,
	provider.UsageCacheRead:  provider.Absent,
	provider.UsageCacheWrite: provider.Absent,
	provider.UsageCost:       provider.Absent,
	provider.AttachImage:     provider.Captured,
	provider.AttachDocument:  provider.Absent,
	provider.AttachFile:      provider.Absent,
}
