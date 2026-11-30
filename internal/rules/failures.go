package rules

import (
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

type failureLog struct {
	byAddr     map[netip.Addr][]time.Time
	recent     []time.Time
	conns      map[netip.Addr]map[uint16]connection
	unpaired   map[netip.Addr][]failureLine
	spikeUntil time.Time
}

// connection is one counted connection, known by its source port, whose later lines are the same attempt.
type connection struct {
	last    time.Time
	user    string
	invalid bool
}

// failureLine is one counted pam_unix line still waiting for the sshd line of its attempt.
type failureLine struct {
	at   time.Time
	user string
}

func newFailureLog() *failureLog {
	return &failureLog{
		byAddr:   make(map[netip.Addr][]time.Time),
		conns:    make(map[netip.Addr]map[uint16]connection),
		unpaired: make(map[netip.Addr][]failureLine),
	}
}

// repeat reports whether ev belongs to an attempt already counted (a line of a known connection, or the sshd half of a pam_unix line), and whether it is the first line of that attempt to name an unknown user.
func (f *failureLog) repeat(ev event.Event) (repeat, firstInvalid bool) {
	addr, port := ev.Remote.Addr(), ev.Remote.Port()
	f.expireAddr(addr, ev.Time)
	// pam_unix logs only rhost, so its line is the one without a port.
	if port == 0 {
		for _, c := range f.conns[addr] {
			if absDuration(ev.Time.Sub(c.last)) <= sameAttempt && sameUser(c.user, ev.User) {
				return true, false
			}
		}
		f.unpaired[addr] = append(f.unpaired[addr], failureLine{at: ev.Time, user: ev.User})
		return false, false
	}
	paired := f.pair(addr, ev)
	c, known := f.conns[addr][port]
	if c.user == "" {
		c.user = ev.User
	}
	firstInvalid = ev.UnknownUser && !c.invalid
	c.invalid = c.invalid || ev.UnknownUser
	c.last = ev.Time
	if f.conns[addr] == nil {
		f.conns[addr] = make(map[uint16]connection)
	}
	f.conns[addr][port] = c
	return known || paired, firstInvalid
}

// pair takes the pam_unix line ev is the sshd half of, if one is waiting.
func (f *failureLog) pair(addr netip.Addr, ev event.Event) bool {
	lines := f.unpaired[addr]
	for i, l := range lines {
		if absDuration(ev.Time.Sub(l.at)) <= sameAttempt && sameUser(l.user, ev.User) {
			if lines = slices.Delete(lines, i, i+1); len(lines) == 0 {
				delete(f.unpaired, addr)
			} else {
				f.unpaired[addr] = lines
			}
			return true
		}
	}
	return false
}

func sameUser(a, b string) bool { return a == "" || b == "" || a == b }

func (f *failureLog) expireAddr(addr netip.Addr, now time.Time) {
	if ls := slices.DeleteFunc(f.unpaired[addr], func(l failureLine) bool { return absDuration(now.Sub(l.at)) > sameAttempt }); len(ls) == 0 {
		delete(f.unpaired, addr)
	} else {
		f.unpaired[addr] = ls
	}
	ports := f.conns[addr]
	for p, c := range ports {
		if absDuration(now.Sub(c.last)) > sameConnection {
			delete(ports, p)
		}
	}
	if len(ports) == 0 {
		delete(f.conns, addr)
	}
}

func (f *failureLog) add(addr netip.Addr, at time.Time) {
	f.byAddr[addr] = insertSorted(f.byAddr[addr], at)
	f.recent = insertSorted(f.recent, at)
	f.recent = trimBefore(f.recent, at.Add(-spikeWindow))
}

func (f *failureLog) from(addr netip.Addr, after, before time.Time) int {
	n := 0
	for _, t := range f.byAddr[addr] {
		if t.After(after) && !t.After(before) {
			n++
		}
	}
	return n
}

func (f *failureLog) expire(now time.Time) {
	for a, ts := range f.byAddr {
		if ts = trimBefore(ts, now.Add(-priorWindow)); len(ts) == 0 {
			delete(f.byAddr, a)
		} else {
			f.byAddr[a] = ts
		}
	}
	f.recent = trimBefore(f.recent, now.Add(-spikeWindow))
	for a, ls := range f.unpaired {
		if ls = slices.DeleteFunc(ls, func(l failureLine) bool { return l.at.Before(now.Add(-sameAttempt)) }); len(ls) == 0 {
			delete(f.unpaired, a)
		} else {
			f.unpaired[a] = ls
		}
	}
	for a, ports := range f.conns {
		for p, c := range ports {
			if c.last.Before(now.Add(-sameConnection)) {
				delete(ports, p)
			}
		}
		if len(ports) == 0 {
			delete(f.conns, a)
		}
	}
}

func insertSorted(ts []time.Time, at time.Time) []time.Time {
	i, _ := slices.BinarySearchFunc(ts, at, compareTime)
	return slices.Insert(ts, i, at)
}

func compareTime(a, b time.Time) int { return a.Compare(b) }

func trimBefore(ts []time.Time, cutoff time.Time) []time.Time {
	i, _ := slices.BinarySearchFunc(ts, cutoff, compareTime)
	return ts[i:]
}

func (e *Engine) failure(ev event.Event) []event.Incident {
	if repeat, firstInvalid := e.failures.repeat(ev); repeat {
		e.digest.repeat(ev, firstInvalid)
		return nil
	}
	addr := ev.Remote.Addr()
	e.failures.add(addr, ev.Time)
	e.digest.failure(ev, e.enrich.Geo(addr))
	n := len(e.failures.recent)
	if e.opts.FailureSpike <= 0 || n <= e.opts.FailureSpike || ev.Time.Before(e.failures.spikeUntil) {
		return nil
	}
	e.failures.spikeUntil = ev.Time.Add(spikeQuiet)
	return []event.Incident{{
		Key:      fmt.Sprintf("spike/%d", ev.Time.Unix()),
		Severity: event.High,
		State:    event.StateOpen,
		Host:     e.opts.Host,
		Context:  event.Context{Reasons: []string{ReasonFailureSpike(n)}},
		Opened:   ev.Time,
		Updated:  ev.Time,
		Sequence: e.next(),
	}}
}
