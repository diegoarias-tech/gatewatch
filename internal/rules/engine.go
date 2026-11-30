package rules

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Engine turns events into incidents and digests; it is safe for concurrent use.
type Engine struct {
	opts   Options
	enrich Enricher
	sink   Sink

	mu         sync.Mutex
	sessions   map[string]*session
	pending    []held
	failures   *failureLog
	medium     []event.Incident
	update     *updateGroup
	digest     digestBuilder
	nextMedium time.Time
	nextDigest time.Time
	nextExpire time.Time
	seq        uint64
}

// New returns an Engine that reports to sink.
func New(opts Options, enrich Enricher, sink Sink) *Engine {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.RootGrace == 0 {
		opts.RootGrace = defaultRootGrace
	}
	now := opts.Now()
	return &Engine{
		opts:       opts,
		enrich:     enrich,
		sink:       sink,
		sessions:   make(map[string]*session),
		failures:   newFailureLog(),
		digest:     newDigestBuilder(now, opts.DigestEvery),
		nextMedium: now.Add(opts.MediumEvery),
		nextDigest: now.Add(opts.DigestEvery),
	}
}

// Handle processes one event and sends whatever must go out at once.
func (e *Engine) Handle(ctx context.Context, ev event.Event) error {
	e.mu.Lock()
	out := e.flushPending(e.opts.Now())
	out = append(out, e.handle(ctx, ev)...)
	e.mu.Unlock()
	return e.send(ctx, out)
}

// Tick flushes held changes, the Medium batch and the digest when they are due and expires old state.
func (e *Engine) Tick(ctx context.Context) error {
	now := e.opts.Now()
	e.mu.Lock()
	var digests []event.Digest
	out := e.flushPending(now)
	if !now.Before(e.nextMedium) {
		out = append(out, e.takeMedium()...)
		e.nextMedium = now.Add(e.opts.MediumEvery)
	}
	if e.opts.DigestEvery > 0 && !now.Before(e.nextDigest) {
		if d, ok := e.digest.build(e.opts.Host, now); ok {
			digests = append(digests, d)
		}
		e.digest = newDigestBuilder(now, e.opts.DigestEvery)
		e.nextDigest = now.Add(e.opts.DigestEvery)
	}
	if !now.Before(e.nextExpire) {
		e.expire(now)
		e.nextExpire = now.Add(expireEvery)
	}
	e.mu.Unlock()

	if err := e.send(ctx, out); err != nil {
		return err
	}
	for _, d := range digests {
		if err := e.sink.Digest(ctx, d); err != nil {
			return fmt.Errorf("send digest: %w", err)
		}
	}
	return nil
}

// Drain handles every held change standalone and sends the Medium batch at once, so a stop loses none of them.
func (e *Engine) Drain(ctx context.Context) error {
	e.mu.Lock()
	var out []event.Incident
	for _, h := range e.pending {
		out = append(out, e.standalone(h.ev)...)
	}
	e.pending = nil
	out = append(out, e.takeMedium()...)
	e.mu.Unlock()
	return e.send(ctx, out)
}

// takeMedium empties the Medium batch, with the package update incident when it changed since it was last sent.
func (e *Engine) takeMedium() []event.Incident {
	out := e.medium
	e.medium = nil
	if u := e.update; u != nil && u.dirty {
		out = append(out, clone(u.inc))
		u.dirty = false
		u.inc.State = event.StateUpdated
	}
	return out
}

// Run calls Tick on every value from tick until ctx ends.
func (e *Engine) Run(ctx context.Context, tick <-chan time.Time) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick:
			if err := e.Tick(ctx); err != nil {
				return err
			}
		}
	}
}

func (e *Engine) send(ctx context.Context, out []event.Incident) error {
	for _, inc := range out {
		if err := e.sink.Incident(ctx, inc); err != nil {
			return fmt.Errorf("send incident %s: %w", inc.Key, err)
		}
	}
	return nil
}

func (e *Engine) handle(ctx context.Context, ev event.Event) []event.Incident {
	switch ev.Kind {
	case event.KindLogin:
		return e.login(ctx, ev)
	case event.KindLogout:
		return e.logout(ev)
	case event.KindLoginFailure:
		return e.failure(ev)
	case event.KindPrivilegeGrant, event.KindPrivilegeFailure, event.KindAccountChange,
		event.KindFileChange, event.KindPortOpen:
		if s := e.sessionFor(ev); s != nil {
			if s.echoes(ev) {
				return nil
			}
			if len(e.pending) > 0 && grantsRoot(ev) && !s.holdsRoot() {
				return []event.Incident{e.absorb(s, ev)}
			}
			return []event.Incident{s.append(ev, e.next())}
		}
		if e.opts.RootGrace > 0 && needsRoot(ev) {
			return e.hold(ev, e.opts.Now())
		}
		return e.standalone(ev)
	case event.KindBoot:
		return e.standalone(ev)
	default:
		e.digest.other(ev)
		return nil
	}
}

func (e *Engine) standalone(ev event.Event) []event.Incident {
	sev, reason := classify(ev)
	if fromUpdate(ev, sev) {
		e.groupUpdate(ev)
		return nil
	}
	if sev == event.Info {
		e.digest.other(ev)
		return nil
	}
	inc := event.Incident{
		Key:      standaloneKey(ev),
		Severity: sev,
		State:    event.StateOpen,
		Host:     e.opts.Host,
		Events:   []event.Event{ev},
		Context:  event.Context{Reasons: []string{reason}},
		Opened:   ev.Time,
		Updated:  ev.Time,
		Sequence: e.next(),
	}
	if sev == event.Medium {
		e.medium = append(e.medium, inc)
		return nil
	}
	return []event.Incident{inc}
}

func standaloneKey(ev event.Event) string {
	subject := ev.User
	if ev.Kind == event.KindFileChange {
		subject = strings.TrimPrefix(ev.Path, "/")
	}
	return fmt.Sprintf("%s/%s/%d", ev.Kind, subject, ev.Time.UnixNano())
}

func classify(ev event.Event) (sev event.Severity, reason string) {
	switch ev.Kind {
	case event.KindPrivilegeFailure:
		return event.High, ReasonPrivilegeRefused(serviceOr(ev, "sudo"), ev.User)
	case event.KindAccountChange:
		return event.High, ReasonAccountChange
	case event.KindFileChange:
		return classifyFile(ev)
	case event.KindPortOpen:
		return event.Medium, ReasonPortOpen(ev.Port, ev.Proto)
	case event.KindBoot:
		if ev.Detail == event.BootUnclean {
			return event.Medium, ReasonUncleanBoot
		}
		return event.Info, ""
	default:
		return event.Info, ""
	}
}

func serviceOr(ev event.Event, fallback string) string {
	if ev.Service != "" {
		return ev.Service
	}
	return fallback
}

func (e *Engine) next() uint64 {
	e.seq++
	return e.seq
}

func (e *Engine) expire(now time.Time) {
	for k, s := range e.sessions {
		if now.Sub(s.inc.Opened) > sessionLife {
			delete(e.sessions, k)
		}
	}
	e.failures.expire(now)
	if u := e.update; u != nil && !u.dirty && now.Sub(u.inc.Updated) > updateGap {
		e.update = nil
	}
}
