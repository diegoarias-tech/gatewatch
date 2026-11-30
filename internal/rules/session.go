package rules

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

type session struct {
	inc    event.Incident
	user   string
	source string
	// silent sessions came from a quiet network; they are kept only to dedupe the second report.
	silent bool
}

func (s *session) append(ev event.Event, seq uint64) event.Incident {
	s.inc.Events = append(s.inc.Events, ev)
	s.inc.State = event.StateUpdated
	s.inc.Updated = ev.Time
	s.inc.Sequence = seq
	if ev.Kind == event.KindFileChange && addsKey(ev) {
		s.inc.Severity = event.Critical
		s.inc.Context.Reasons = append(s.inc.Context.Reasons, ReasonKeyInSession)
	}
	return clone(s.inc)
}

func (s *session) close(ev event.Event, seq uint64) event.Incident {
	s.inc.Events = append(s.inc.Events, ev)
	s.inc.State = event.StateClosed
	s.inc.Updated = ev.Time
	s.inc.Sequence = seq
	return clone(s.inc)
}

// ends reports whether logout ends s: the same account, and the same remote or sshd process when both sides know it.
func (s *session) ends(logout event.Event) bool {
	first := s.inc.Events[0]
	if s.user != logout.User {
		return false
	}
	switch {
	case logout.Remote.IsValid() && first.Remote.IsValid():
		return sameRemote(logout.Remote, first.Remote)
	case logout.PID != 0 && first.PID != 0:
		return logout.PID == first.PID
	}
	return true
}

// claims reports whether ev belongs to s: the session's own account, or a change root can make while s holds root.
func (s *session) claims(ev event.Event) bool {
	switch {
	case ev.Kind == event.KindAccountChange:
		return s.holdsRoot()
	case s.owns(ev):
		return true
	case ev.User == "root", ev.User == "", ev.Kind == event.KindFileChange, ev.Kind == event.KindPortOpen:
		return s.holdsRoot()
	}
	return false
}

func (s *session) owns(ev event.Event) bool {
	return ev.User != "" && ev.User == s.user
}

// echoes reports whether ev only repeats an account change already in s: a modified account file close to it in time.
func (s *session) echoes(ev event.Event) bool {
	if ev.Kind != event.KindFileChange || ev.Change != event.ChangeModified || !slices.Contains(accountFiles, ev.Path) {
		return false
	}
	return slices.ContainsFunc(s.inc.Events, func(a event.Event) bool {
		return a.Kind == event.KindAccountChange && absDuration(ev.Time.Sub(a.Time)) <= accountEcho
	})
}

func (s *session) holdsRoot() bool {
	if s.user == "root" {
		return true
	}
	for _, ev := range s.inc.Events {
		if ev.Kind == event.KindPrivilegeGrant && ev.Target == "root" {
			return true
		}
	}
	return false
}

var accountFiles = []string{"/etc/passwd", "/etc/shadow", "/etc/group", "/etc/gshadow"}

func clone(inc event.Incident) event.Incident {
	inc.Events = append([]event.Event(nil), inc.Events...)
	inc.Context.Reasons = append([]string(nil), inc.Context.Reasons...)
	return inc
}

func (e *Engine) login(ctx context.Context, ev event.Event) []event.Incident {
	if e.duplicate(ev) {
		return nil
	}
	addr := ev.Remote.Addr()
	c := e.context(ev)
	sev := event.High
	switch {
	case c.PriorFailures > 0 || (c.KeyOnlyHost && ev.Method == "password"):
		sev = event.Critical
	case e.enrich.Quiet(addr):
		sev = event.Info
	}
	if err := e.enrich.RecordLogin(ctx, ev.User, addr, ev.Time); err != nil {
		slog.WarnContext(ctx, "record login", "user", ev.User, "remote", addr, "err", err)
	}
	inc := event.Incident{
		Key:      fmt.Sprintf("login/%s/%s/%d", ev.User, addr, ev.Time.Unix()),
		Severity: sev,
		State:    event.StateOpen,
		Host:     e.opts.Host,
		Events:   []event.Event{ev},
		Context:  c,
		Opened:   ev.Time,
		Updated:  ev.Time,
		Sequence: e.next(),
	}
	s := &session{inc: inc, user: ev.User, source: ev.Source, silent: sev == event.Info}
	e.sessions[inc.Key] = s
	if sev == event.Info {
		e.digest.other(ev)
		return nil
	}
	out := []event.Incident{clone(inc)}
	if len(e.pending) > 0 && s.holdsRoot() {
		out = append(out, e.absorb(s))
	}
	return out
}

func (e *Engine) logout(ev event.Event) []event.Incident {
	var key string
	for k, s := range e.sessions {
		if !s.ends(ev) {
			continue
		}
		if key != "" {
			return nil
		}
		key = k
	}
	s, ok := e.sessions[key]
	if !ok {
		return nil
	}
	delete(e.sessions, key)
	if s.silent {
		return nil
	}
	return []event.Incident{s.close(ev, e.next())}
}

func (e *Engine) context(ev event.Event) event.Context {
	addr := ev.Remote.Addr()
	geo := e.enrich.Geo(addr)
	c := event.Context{
		Geo:              geo,
		FirstFromAddress: e.enrich.FirstFromAddress(ev.User, addr),
		FirstFromNetwork: e.enrich.FirstFromNetwork(ev.User, addr),
		FirstFromCountry: geo.CountryCode != "" && e.enrich.FirstFromCountry(ev.User, geo.CountryCode),
		PriorFailures:    e.failures.from(addr, ev.Time.Add(-priorWindow), ev.Time),
		KeyOnlyHost:      e.enrich.KeyOnly(),
	}
	if c.PriorFailures > 0 {
		c.Reasons = append(c.Reasons, ReasonPriorFailures(c.PriorFailures))
	}
	if c.KeyOnlyHost && ev.Method == "password" {
		c.Reasons = append(c.Reasons, ReasonPasswordOnKeyOnly)
	}
	switch {
	case c.FirstFromCountry:
		c.Reasons = append(c.Reasons, ReasonFirstFromCountry)
	case c.FirstFromNetwork:
		c.Reasons = append(c.Reasons, ReasonFirstFromNetwork)
	case c.FirstFromAddress:
		c.Reasons = append(c.Reasons, ReasonFirstFromAddress)
	}
	return c
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (e *Engine) duplicate(ev event.Event) bool {
	for _, s := range e.sessions {
		first := s.inc.Events[0]
		if s.user == ev.User && first.Remote.Addr() == ev.Remote.Addr() && s.source != ev.Source &&
			absDuration(ev.Time.Sub(first.Time)) <= dedupeWindow {
			return true
		}
	}
	return false
}

func (e *Engine) sessionFor(ev event.Event) *session {
	var best *session
	for _, s := range e.sessions {
		if s.silent || !s.claims(ev) {
			continue
		}
		age := ev.Time.Sub(s.inc.Opened)
		if age < 0 || age > sessionWindow {
			continue
		}
		if best == nil || preferred(s, best, ev) {
			best = s
		}
	}
	return best
}

// preferred reports whether s should claim ev over best: the owner's own session first, then the newest.
func preferred(s, best *session, ev event.Event) bool {
	if s.owns(ev) != best.owns(ev) {
		return s.owns(ev)
	}
	return s.inc.Opened.After(best.inc.Opened)
}

func sameRemote(a, b netip.AddrPort) bool {
	return a.Addr() == b.Addr() && (a.Port() == 0 || b.Port() == 0 || a.Port() == b.Port())
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
