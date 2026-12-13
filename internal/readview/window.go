package readview

type turnWindow struct {
	newestFirst  []turnView
	cost, budget int
}

func (w *turnWindow) add(t turnView) bool {
	if len(w.newestFirst) > 0 && w.cost+t.cost > w.budget {
		return false
	}
	w.newestFirst = append(w.newestFirst, t)
	w.cost += t.cost
	return true
}

func (w *turnWindow) oldest() int { return w.newestFirst[len(w.newestFirst)-1].Seq }

func (w *turnWindow) ordered() []turnView {
	out := make([]turnView, len(w.newestFirst))
	for i, t := range w.newestFirst {
		out[len(out)-1-i] = t
	}
	return out
}
