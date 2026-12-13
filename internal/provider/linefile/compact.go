package linefile

import "asx/internal/model"

type turnKey struct {
	session model.SessionKey
	seq     int
}

type itemKey struct {
	session   model.SessionKey
	turn, seq int
}

type attachmentKey struct {
	session           model.SessionKey
	turn, item, index int
}

type usageKey struct {
	session model.SessionKey
	key     string
}

func lastBy[T any, K comparable](xs []T, key func(T) K) []T {
	if len(xs) < 2 {
		return xs
	}
	last := make(map[K]int, len(xs))
	for i, x := range xs {
		last[key(x)] = i
	}
	if len(last) == len(xs) {
		return xs
	}
	out := make([]T, 0, len(last))
	for i, x := range xs {
		if last[key(x)] == i {
			out = append(out, x)
		}
	}
	return out
}

func Compact(b *model.Batch) {
	b.Sessions = lastBy(b.Sessions, func(s model.Session) model.SessionKey { return s.Key })
	b.Turns = lastBy(b.Turns, func(t model.Turn) turnKey { return turnKey{t.Session, t.Seq} })
	b.Items = lastBy(b.Items, func(i model.Item) itemKey { return itemKey{i.Session, i.TurnSeq, i.Seq} })
	b.ToolCalls = lastBy(b.ToolCalls, func(c model.ToolCall) itemKey { return itemKey{c.Session, c.TurnSeq, c.ItemSeq} })
	b.Usage = lastBy(b.Usage, func(u model.Usage) usageKey { return usageKey{u.Session, u.Key} })
	b.Titles = lastBy(b.Titles, func(t model.SessionTitle) model.SessionKey { return t.Session })
	b.Attachments = lastBy(b.Attachments, func(a model.Attachment) attachmentKey {
		return attachmentKey{a.Session, a.TurnSeq, a.ItemSeq, a.Index}
	})
}
