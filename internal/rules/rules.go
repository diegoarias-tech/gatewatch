// Package rules correlates events into incidents, gives each a severity and routes it.
package rules

import (
	"context"
	"net/netip"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Enricher looks up address, user and host details for the engine.
type Enricher interface {
	Geo(addr netip.Addr) event.Geo
	FirstFromAddress(user string, addr netip.Addr) bool
	FirstFromNetwork(user string, addr netip.Addr) bool
	FirstFromCountry(user, countryCode string) bool
	Quiet(addr netip.Addr) bool
	KeyOnly() bool
	RecordLogin(ctx context.Context, user string, addr netip.Addr, at time.Time) error
}

// Sink receives what the engine decides to send.
type Sink interface {
	Incident(ctx context.Context, inc event.Incident) error
	Digest(ctx context.Context, d event.Digest) error
}

// Options configures an Engine.
type Options struct {
	Host        event.Host
	MediumEvery time.Duration
	// DigestEvery is how often the digest goes out; zero sends none and gathers nothing for one.
	DigestEvery time.Duration
	// FailureSpike is the failed logins per minute above which one alert goes out; zero never alerts.
	FailureSpike int
	// RootGrace is how long a change only root can make waits for a session to gain root; zero means 3 seconds, negative never waits.
	RootGrace time.Duration
	Now       func() time.Time
}

const (
	sessionWindow = 15 * time.Minute
	sessionLife   = 24 * time.Hour
	priorWindow   = 15 * time.Minute
	dedupeWindow  = 10 * time.Second
	sameAttempt   = 2 * time.Second
	// sshd drops a connection that has not authenticated after LoginGraceTime, 2 minutes by default.
	sameConnection = 2 * time.Minute
	spikeWindow    = time.Minute
	spikeQuiet     = 10 * time.Minute

	defaultRootGrace = 3 * time.Second
	accountEcho      = 5 * time.Second
	// updateGap is how long a package update can go without changing a watched file and still be the same update.
	updateGap   = 10 * time.Minute
	maxPending  = 1024
	expireEvery = 10 * time.Second
)
