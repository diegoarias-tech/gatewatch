package daemon

import (
	"net/netip"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/state"
)

type asnGeo uint32

func (a asnGeo) Lookup(netip.Addr) event.Geo { return event.Geo{ASN: uint32(a), CountryCode: "NL"} }

func TestEnricher(t *testing.T) {
	store, err := state.Open(t.TempDir(), state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	addr := netip.MustParseAddr("203.0.113.7")

	var quiet config.Prefix
	if err := quiet.UnmarshalText([]byte("100.64.0.0/10")); err != nil {
		t.Fatal(err)
	}
	e := &enricher{geo: asnGeo(64500), store: store, quiet: []config.Prefix{quiet}}

	if !e.FirstFromAddress("alice", addr) || !e.FirstFromNetwork("alice", addr) || !e.FirstFromCountry("alice", "NL") {
		t.Fatal("a user with no history should be new from everywhere")
	}
	if err := e.RecordLogin(t.Context(), "alice", addr, time.Now()); err != nil {
		t.Fatal(err)
	}
	if e.FirstFromAddress("alice", addr) || e.FirstFromNetwork("alice", addr) || e.FirstFromCountry("alice", "NL") {
		t.Error("a recorded login should be remembered")
	}

	if !e.Quiet(netip.MustParseAddr("100.100.1.2")) || e.Quiet(addr) {
		t.Error("quiet networks not applied")
	}
	e.setQuiet(nil)
	if e.Quiet(netip.MustParseAddr("100.100.1.2")) {
		t.Error("reloaded quiet networks not applied")
	}

	if e.KeyOnly() {
		t.Error("key-only before any policy was read")
	}
	e.setKeyOnly(true)
	if !e.KeyOnly() {
		t.Error("key-only not applied")
	}
}

func TestEnricherUnknownPlace(t *testing.T) {
	store, err := state.Open(t.TempDir(), state.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	e := &enricher{geo: noGeo{}, store: store}
	addr := netip.MustParseAddr("203.0.113.7")
	if e.FirstFromNetwork("alice", addr) || e.FirstFromCountry("alice", "") {
		t.Error("an address no database places should never count as a new network or country")
	}
}
