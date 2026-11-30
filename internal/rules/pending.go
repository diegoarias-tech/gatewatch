package rules

import (
	"slices"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// held is an event waiting for a session to gain root, with the time it arrived.
type held struct {
	ev event.Event
	at time.Time
}

// needsRoot reports whether a session holding root may claim ev, so it waits for one when no session claims it.
func needsRoot(ev event.Event) bool {
	switch ev.Kind {
	case event.KindAccountChange, event.KindFileChange, event.KindPortOpen:
		return true
	}
	return false
}

// hold keeps ev until a session gains root or the grace period ends, handling the oldest standalone when full.
func (e *Engine) hold(ev event.Event, now time.Time) []event.Incident {
	var out []event.Incident
	if len(e.pending) >= maxPending {
		out = e.standalone(e.pending[0].ev)
		e.pending = slices.Delete(e.pending, 0, 1)
	}
	e.pending = append(e.pending, held{ev: ev, at: now})
	return out
}

// flushPending handles standalone every held event whose grace period ended before now.
func (e *Engine) flushPending(now time.Time) []event.Incident {
	var out []event.Incident
	n := 0
	for _, h := range e.pending {
		if now.Sub(h.at) <= e.opts.RootGrace {
			break
		}
		out = append(out, e.standalone(h.ev)...)
		n++
	}
	e.pending = slices.Delete(e.pending, 0, n)
	return out
}

// absorb appends to s, which now holds root, ev and every held event that is not an echo, in time order; it returns the session's last state.
func (e *Engine) absorb(s *session, evs ...event.Event) event.Incident {
	for _, h := range e.pending {
		evs = append(evs, h.ev)
	}
	e.pending = nil
	slices.SortStableFunc(evs, func(a, b event.Event) int { return a.Time.Compare(b.Time) })
	inc := clone(s.inc)
	for _, ev := range evs {
		if !s.echoes(ev) {
			inc = s.append(ev, e.next())
		}
	}
	return inc
}

func grantsRoot(ev event.Event) bool {
	return ev.Kind == event.KindPrivilegeGrant && ev.Target == "root"
}
