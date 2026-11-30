package rules

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

type fakeEnricher struct {
	quiet       netip.Prefix
	keyOnly     bool
	knownNet    bool
	recorded    int
	countryCode string
}

func (f *fakeEnricher) Geo(netip.Addr) event.Geo                 { return event.Geo{CountryCode: f.countryCode} }
func (f *fakeEnricher) FirstFromAddress(string, netip.Addr) bool { return !f.knownNet }
func (f *fakeEnricher) FirstFromNetwork(string, netip.Addr) bool { return !f.knownNet }
func (f *fakeEnricher) FirstFromCountry(string, string) bool     { return false }
func (f *fakeEnricher) Quiet(a netip.Addr) bool                  { return f.quiet.IsValid() && f.quiet.Contains(a) }
func (f *fakeEnricher) KeyOnly() bool                            { return f.keyOnly }
func (f *fakeEnricher) RecordLogin(context.Context, string, netip.Addr, time.Time) error {
	f.recorded++
	return nil
}

type recordingSink struct {
	mu        sync.Mutex
	incidents []event.Incident
	digests   []event.Digest
}

func (s *recordingSink) Incident(_ context.Context, inc event.Incident) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.incidents = append(s.incidents, inc)
	return nil
}

func (s *recordingSink) Digest(_ context.Context, d event.Digest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.digests = append(s.digests, d)
	return nil
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time          { return c.now }
func (c *clock) Advance(d time.Duration) { c.now = c.now.Add(d) }

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func newTestEngine(en *fakeEnricher) (*Engine, *recordingSink, *clock) {
	c := &clock{now: t0}
	sink := &recordingSink{}
	e := New(Options{
		Host:         event.Host{Name: "web-1"},
		MediumEvery:  10 * time.Minute,
		DigestEvery:  time.Hour,
		FailureSpike: 5,
		Now:          c.Now,
	}, en, sink)
	return e, sink, c
}

func remote(s string) netip.AddrPort { return netip.MustParseAddrPort(s) }

func login(at time.Time, user, addr, source, method string) event.Event {
	return event.Event{Kind: event.KindLogin, Time: at, Source: source, User: user, Remote: remote(addr), Method: method}
}

func failed(at time.Time, user, addr string) event.Event {
	return event.Event{Kind: event.KindLoginFailure, Time: at, Source: "journal", User: user, Remote: remote(addr), Method: "password"}
}

func failedUnknown(at time.Time, addr string) event.Event {
	return event.Event{Kind: event.KindLoginFailure, Time: at, Source: "journal", UnknownUser: true, Remote: remote(addr), Method: "password"}
}
