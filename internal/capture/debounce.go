package capture

import (
	"time"

	"asx/internal/model"
	"asx/internal/provider"
)

type dirtySource struct {
	provider provider.Provider
	ref      model.SourceRef
	first    time.Time
	due      time.Time
}

// sourceDebouncer is owned by Run. Each source gets a quiet period, bounded
// by four periods since its first event, so continuous output cannot starve it.
type sourceDebouncer struct {
	delay   time.Duration
	sources map[model.SourceRef]dirtySource
}

func newSourceDebouncer(delay time.Duration) *sourceDebouncer {
	return &sourceDebouncer{delay: delay, sources: make(map[model.SourceRef]dirtySource)}
}
func (d *sourceDebouncer) add(now time.Time, p provider.Provider, ref model.SourceRef) {
	source, ok := d.sources[ref]
	if !ok {
		source = dirtySource{provider: p, ref: ref, first: now}
	}
	source.due = now.Add(d.delay)
	// Addition avoids overflowing the duration when a caller sets a large delay.
	latest := source.first.Add(d.delay).Add(d.delay).Add(d.delay).Add(d.delay)
	if source.due.After(latest) {
		source.due = latest
	}
	d.sources[ref] = source
}
func (d *sourceDebouncer) next() (time.Time, bool) {
	var next time.Time
	for _, source := range d.sources {
		if next.IsZero() || source.due.Before(next) {
			next = source.due
		}
	}
	return next, !next.IsZero()
}
func (d *sourceDebouncer) ready(now time.Time) []dirtySource {
	var ready []dirtySource
	for ref, source := range d.sources {
		if !source.due.After(now) {
			ready = append(ready, source)
			delete(d.sources, ref)
		}
	}
	return ready
}
