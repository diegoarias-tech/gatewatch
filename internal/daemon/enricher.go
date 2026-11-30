package daemon

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/enrich"
	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/state"
)

type geoLookup interface {
	Lookup(addr netip.Addr) event.Geo
}

type enricher struct {
	geo   geoLookup
	store *state.Store

	mu      sync.RWMutex
	quiet   []config.Prefix
	keyOnly bool
}

func (e *enricher) Geo(addr netip.Addr) event.Geo { return e.geo.Lookup(addr) }

func (e *enricher) FirstFromAddress(user string, addr netip.Addr) bool {
	return e.store.FirstFromAddress(user, addr)
}

func (e *enricher) FirstFromNetwork(user string, addr netip.Addr) bool {
	asn := e.geo.Lookup(addr).ASN
	return asn != 0 && e.store.FirstFromNetwork(user, asn)
}

func (e *enricher) FirstFromCountry(user, code string) bool {
	return code != "" && e.store.FirstFromCountry(user, code)
}

func (e *enricher) Quiet(addr netip.Addr) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return enrich.Quiet(addr, e.quiet)
}

func (e *enricher) KeyOnly() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.keyOnly
}

func (e *enricher) RecordLogin(_ context.Context, user string, addr netip.Addr, at time.Time) error {
	e.store.Record(state.Login{User: user, Addr: addr, Geo: e.geo.Lookup(addr), Time: at})
	return nil
}

func (e *enricher) setQuiet(networks []config.Prefix) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.quiet = networks
}

func (e *enricher) setKeyOnly(v bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.keyOnly = v
}
