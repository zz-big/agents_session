package providertest

import (
	"fmt"
	"slices"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/store/storetest"
)

func anyTurn(c storetest.Content, f func(model.Turn) bool) bool {
	return slices.ContainsFunc(c.Turns, f)
}
func anyItem(c storetest.Content, kind model.ItemKind) bool {
	return slices.ContainsFunc(c.Items, func(i model.Item) bool { return i.Kind == kind })
}
func anyTool(c storetest.Content, f func(model.ToolCall) bool) bool {
	return slices.ContainsFunc(c.ToolCalls, f)
}
func anyUsage(c storetest.Content, f func(model.Usage) bool) bool {
	return slices.ContainsFunc(c.Usage, f)
}
func anyAttachment(c storetest.Content, kind model.AttachmentKind) bool {
	return slices.ContainsFunc(c.Attachments, func(a model.Attachment) bool { return a.Kind == kind })
}

var produces = map[provider.Field]func(storetest.Content) bool{
	provider.SessionCwd:     func(c storetest.Content) bool { return c.Session.Cwd != nil },
	provider.SessionBranch:  func(c storetest.Content) bool { return c.Session.Branch != nil },
	provider.SessionRepo:    func(c storetest.Content) bool { return c.Session.Repo != nil },
	provider.SessionVersion: func(c storetest.Content) bool { return c.Session.AgentVersion != nil },
	provider.SessionTitle:   func(c storetest.Content) bool { return c.Title != nil },
	provider.SessionParent:  func(c storetest.Content) bool { return c.Session.ParentID != nil },
	provider.TurnNativeID: func(c storetest.Content) bool {
		return anyTurn(c, func(t model.Turn) bool { return t.NativeID != nil })
	},
	provider.TurnModel:   func(c storetest.Content) bool { return anyTurn(c, func(t model.Turn) bool { return t.Model != nil }) },
	provider.TurnEndedAt: func(c storetest.Content) bool { return anyTurn(c, func(t model.Turn) bool { return t.EndedAt != nil }) },
	provider.TurnInterrupted: func(c storetest.Content) bool {
		return anyTurn(c, func(t model.Turn) bool { return t.End == model.TurnInterrupted })
	},
	provider.TurnError: func(c storetest.Content) bool {
		return anyTurn(c, func(t model.Turn) bool { return t.End == model.TurnError })
	},
	provider.ItemReasoning:  func(c storetest.Content) bool { return anyItem(c, model.ItemReasoning) },
	provider.ItemToolCall:   func(c storetest.Content) bool { return anyItem(c, model.ItemToolCall) },
	provider.ItemCompaction: func(c storetest.Content) bool { return anyItem(c, model.ItemCompaction) },
	provider.ToolArgs: func(c storetest.Content) bool {
		return anyTool(c, func(t model.ToolCall) bool { return t.ArgSummary != nil })
	},
	provider.ToolResult: func(c storetest.Content) bool {
		return anyTool(c, func(t model.ToolCall) bool { return t.ResultItemSeq != nil })
	},
	provider.ToolOK: func(c storetest.Content) bool { return anyTool(c, func(t model.ToolCall) bool { return t.OK != nil }) },
	provider.ToolDuration: func(c storetest.Content) bool {
		return anyTool(c, func(t model.ToolCall) bool { return t.Duration != nil })
	},
	provider.UsageTokens: func(c storetest.Content) bool {
		return anyUsage(c, func(u model.Usage) bool { return u.InputTokens != nil || u.OutputTokens != nil })
	},
	provider.UsageCacheRead: func(c storetest.Content) bool {
		return anyUsage(c, func(u model.Usage) bool { return u.CacheRead != nil })
	},
	provider.UsageCacheWrite: func(c storetest.Content) bool {
		return anyUsage(c, func(u model.Usage) bool { return u.CacheWrite != nil })
	},
	provider.UsageCost: func(c storetest.Content) bool {
		return anyUsage(c, func(u model.Usage) bool { return u.CostUSD != nil })
	},
	provider.AttachImage:    func(c storetest.Content) bool { return anyAttachment(c, model.AttachmentImage) },
	provider.AttachDocument: func(c storetest.Content) bool { return anyAttachment(c, model.AttachmentDocument) },
	provider.AttachFile:     func(c storetest.Content) bool { return anyAttachment(c, model.AttachmentFile) },
}

func Produced(snaps ...storetest.Snapshot) map[provider.Field]bool {
	out := map[provider.Field]bool{}
	for _, snap := range snaps {
		for _, c := range snap.Sessions {
			for f, p := range produces {
				if p(c) {
					out[f] = true
				}
			}
		}
	}
	return out
}

func coverageProblems(cov provider.Coverage, produced map[provider.Field]bool) []string {
	var out []string
	for _, f := range provider.Fields {
		s, ok := cov[f]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s is not declared", f))
		case s != provider.Absent && s != provider.Captured && s != provider.Missing:
			out = append(out, fmt.Sprintf("%s has invalid support %d", f, s))
		case s == provider.Captured && !produced[f]:
			out = append(out, fmt.Sprintf("%s is declared captured but no fixture produces it", f))
		case s != provider.Captured && produced[f]:
			out = append(out, fmt.Sprintf("%s is produced by a fixture but not declared captured", f))
		}
	}
	for f := range cov {
		if !slices.Contains(provider.Fields, f) {
			out = append(out, fmt.Sprintf("%s is not a known field", f))
		}
	}
	slices.Sort(out)
	return out
}

func Coverage(t *testing.T, newProvider func(home string) provider.Provider, cases []FileCase) {
	t.Helper()
	var snaps []storetest.Snapshot
	for _, c := range cases {
		snaps = append(snaps, Parse(t, newProvider, c))
	}
	for _, problem := range coverageProblems(newProvider(t.TempDir()).Info().Coverage, Produced(snaps...)) {
		t.Error(problem)
	}
}

func invariantProblems(snap storetest.Snapshot) []string {
	var out []string
	add := func(key model.SessionKey, format string, args ...any) {
		out = append(out, key.NativeID+": "+fmt.Sprintf(format, args...))
	}
	for _, c := range snap.Sessions {
		s := c.Session
		if s.RepoID != nil {
			add(s.Key, "provider set RepoID; capture derives it")
		}
		if s.StartedAt != nil && s.LastActiveAt != nil && s.LastActiveAt.Before(*s.StartedAt) {
			add(s.Key, "last active %v before start %v", s.LastActiveAt, s.StartedAt)
		}
		kinds := map[[2]int]model.ItemKind{}
		for _, it := range c.Items {
			kinds[[2]int{it.TurnSeq, it.Seq}] = it.Kind
			if it.Text != nil && int64(len(*it.Text)) > it.Bytes {
				add(s.Key, "item %d/%d text is longer than its byte count", it.TurnSeq, it.Seq)
			}
			if it.Text != nil && int64(len(*it.Text)) < it.Bytes && it.Kind != model.ItemToolCall && it.Kind != model.ItemToolResult && it.Kind != model.ItemReasoning {
				add(s.Key, "item %d/%d of kind %s is shorter than its byte count; only tool text is truncated and only reasoning has hidden bytes", it.TurnSeq, it.Seq, it.Kind)
			}
		}
		for _, call := range c.ToolCalls {
			if call.Name == "" {
				add(s.Key, "tool call %d/%d has no name", call.TurnSeq, call.ItemSeq)
			}
			if call.ResultItemSeq != nil && kinds[[2]int{call.TurnSeq, *call.ResultItemSeq}] != model.ItemToolResult {
				add(s.Key, "tool call %d/%d result %d is not a tool_result item in its turn", call.TurnSeq, call.ItemSeq, *call.ResultItemSeq)
			}
		}
	}
	return out
}
