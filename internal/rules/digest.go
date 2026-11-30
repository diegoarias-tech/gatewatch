package rules

import (
	"net/netip"
	"slices"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// digestBuilder gathers the next digest; when the digest is off it stores nothing.
type digestBuilder struct {
	off    bool
	from   time.Time
	groups map[netip.Addr]*event.FailureGroup
	others []event.Event
	total  int
}

func newDigestBuilder(from time.Time, every time.Duration) digestBuilder {
	return digestBuilder{off: every <= 0, from: from, groups: make(map[netip.Addr]*event.FailureGroup)}
}

func (d *digestBuilder) failure(ev event.Event, geo event.Geo) {
	if d.off {
		return
	}
	addr := ev.Remote.Addr()
	g, ok := d.groups[addr]
	if !ok {
		g = &event.FailureGroup{Remote: addr, Geo: geo, First: ev.Time}
		d.groups[addr] = g
	}
	g.Attempts++
	g.Last = ev.Time
	d.total++
	account(g, ev)
	if ev.Method != "" {
		addUnique(&g.Methods, ev.Method)
	}
}

// repeat takes who a later line of an attempt already counted names, without counting the attempt or its unknown user again.
func (d *digestBuilder) repeat(ev event.Event, firstInvalid bool) {
	g, ok := d.groups[ev.Remote.Addr()]
	if !ok || ev.UnknownUser && !firstInvalid {
		return
	}
	account(g, ev)
}

func account(g *event.FailureGroup, ev event.Event) {
	switch {
	case ev.UnknownUser:
		g.Invalid++
	case ev.User != "":
		addUnique(&g.Accounts, ev.User)
	}
}

func addUnique(s *[]string, v string) {
	if !slices.Contains(*s, v) {
		*s = append(*s, v)
	}
}

func (d *digestBuilder) other(ev event.Event) {
	if d.off {
		return
	}
	d.others = append(d.others, ev)
}

func (d *digestBuilder) build(host event.Host, to time.Time) (event.Digest, bool) {
	if d.total == 0 && len(d.others) == 0 {
		return event.Digest{}, false
	}
	out := event.Digest{Host: host, From: d.from, To: to, Total: d.total, Other: d.others}
	for _, g := range d.groups {
		out.Failures = append(out.Failures, *g)
	}
	slices.SortFunc(out.Failures, func(a, b event.FailureGroup) int {
		if a.Attempts != b.Attempts {
			return b.Attempts - a.Attempts
		}
		return a.Remote.Compare(b.Remote)
	})
	return out, true
}
