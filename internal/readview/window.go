package readview

// turnWindow owns the budget, suffix and omitted prefix. A sole oversized
// turn is retained; adding a newer turn can evict it normally.
type turnWindow struct {
	turns               []turnView
	cost, total, budget int
	omitted             *Omission
}

func (w *turnWindow) add(t turnView) {
	w.turns = append(w.turns, t)
	w.cost += t.cost
	w.total += t.cost
	for len(w.turns) > 1 && w.cost > w.budget {
		dropped := w.turns[0]
		if w.omitted == nil {
			w.omitted = &Omission{First: dropped.Seq}
		}
		w.omitted.Last = dropped.Seq
		w.omitted.Count++
		w.cost -= dropped.cost
		w.turns[0] = turnView{}
		w.turns = w.turns[1:]
	}
}
