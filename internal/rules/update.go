package rules

import (
	"fmt"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// updateGroup is the incident that gathers the watched files one package update changed, with whether it changed since it was sent.
type updateGroup struct {
	inc   event.Incident
	dirty bool
}

// fromUpdate reports whether ev is a High file change by a package manager; Critical changes keep their own alert.
func fromUpdate(ev event.Event, sev event.Severity) bool {
	return ev.Kind == event.KindFileChange && ev.Updater != "" && sev == event.High && !authorizedKeys(ev.Path)
}

// groupUpdate adds ev to the current update's incident, or opens a new one after updateGap without a change.
func (e *Engine) groupUpdate(ev event.Event) {
	u := e.update
	if u == nil || ev.Time.Sub(u.inc.Updated) > updateGap || u.inc.Context.Updater != ev.Updater {
		if u != nil && u.dirty {
			e.medium = append(e.medium, clone(u.inc))
		}
		u = &updateGroup{inc: event.Incident{
			Key:      fmt.Sprintf("package_update/%d", ev.Time.UnixNano()),
			Severity: event.Medium,
			State:    event.StateOpen,
			Host:     e.opts.Host,
			Context:  event.Context{Updater: ev.Updater, Reasons: []string{ReasonPackageUpdate(ev.Updater)}},
			Opened:   ev.Time,
		}}
		e.update = u
	}
	u.inc.Events = append(u.inc.Events, ev)
	u.inc.Updated = ev.Time
	u.inc.Sequence = e.next()
	u.dirty = true
}
