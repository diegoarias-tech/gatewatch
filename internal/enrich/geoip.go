// Package enrich adds what gatewatch can learn offline about an event: place, network, quiet networks and the host's SSH policy.
package enrich

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"

	"github.com/oschwald/maxminddb-golang/v2"
)

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// GeoIP places addresses using one or more MaxMind-format databases, such as a combined one or separate country and ASN files.
type GeoIP struct {
	readers []*maxminddb.Reader
	logger  *slog.Logger
	failed  sync.Once
}

type record struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	ASN uint32 `maxminddb:"autonomous_system_number"`
	Org string `maxminddb:"autonomous_system_organization"`
}

// OpenGeoIP opens every database it can; one that is missing or unreadable is logged once and skipped, so lookups degrade to an empty Geo.
func OpenGeoIP(logger *slog.Logger, paths ...string) *GeoIP {
	g := &GeoIP{logger: logger}
	for _, p := range paths {
		r, err := maxminddb.Open(p)
		if err != nil {
			logger.Warn("geoip database unavailable, alerts will have no location", "path", p, "err", err)
			continue
		}
		g.readers = append(g.readers, r)
	}
	return g
}

// Lookup returns what the databases have for addr; the first database with a field wins.
func (g *GeoIP) Lookup(addr netip.Addr) Geo {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return Geo{}
	}
	if IsLocal(addr) {
		return Geo{Local: true}
	}
	var geo Geo
	for _, r := range g.readers {
		var rec record
		if err := r.Lookup(addr).Decode(&rec); err != nil {
			g.failed.Do(func() { g.logger.Warn("geoip lookup failed", "addr", addr, "err", err) })
			continue
		}
		merge(&geo, rec)
	}
	return geo
}

// Close releases every open database.
func (g *GeoIP) Close() error {
	var errs []error
	for _, r := range g.readers {
		if err := r.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close geoip database: %w", err))
		}
	}
	return errors.Join(errs...)
}

// IsLocal reports whether addr belongs to a private, loopback, CGNAT, link-local or ULA network.
func IsLocal(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || cgnat.Contains(addr)
}

func merge(geo *Geo, rec record) {
	fill(&geo.CountryCode, rec.Country.ISOCode)
	fill(&geo.Country, rec.Country.Names["en"])
	fill(&geo.City, rec.City.Names["en"])
	fill(&geo.Org, rec.Org)
	if geo.ASN == 0 {
		geo.ASN = rec.ASN
	}
}

func fill(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}
