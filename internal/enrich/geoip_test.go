package enrich

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"

	"github.com/diegoarias-tech/gatewatch/internal/config"
)

func writeMMDB(t *testing.T, name string, records map[string]mmdbtype.Map) string {
	t.Helper()
	w, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: "gatewatch-test", RecordSize: 24})
	if err != nil {
		t.Fatal(err)
	}
	for cidr, rec := range records {
		_, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Insert(n, rec); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(t.TempDir(), name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteTo(f); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func country(code, name, city string) mmdbtype.Map {
	m := mmdbtype.Map{"country": mmdbtype.Map{
		"iso_code": mmdbtype.String(code),
		"names":    mmdbtype.Map{"en": mmdbtype.String(name)},
	}}
	if city != "" {
		m["city"] = mmdbtype.Map{"names": mmdbtype.Map{"en": mmdbtype.String(city)}}
	}
	return m
}

func asn(n uint32, org string) mmdbtype.Map {
	return mmdbtype.Map{
		"autonomous_system_number":       mmdbtype.Uint32(n),
		"autonomous_system_organization": mmdbtype.String(org),
	}
}

func TestGeoIPLookup(t *testing.T) {
	countries := writeMMDB(t, "country.mmdb", map[string]mmdbtype.Map{
		"81.2.69.0/24":   country("GB", "United Kingdom", "London"),
		"2a02:c7f::/32":  country("GB", "United Kingdom", ""),
		"89.160.20.0/24": country("SE", "Sweden", ""),
	})
	asns := writeMMDB(t, "asn.mmdb", map[string]mmdbtype.Map{
		"81.2.69.0/24": asn(20712, "Andrews & Arnold Ltd"),
	})
	combined := writeMMDB(t, "combined.mmdb", map[string]mmdbtype.Map{
		"81.2.69.0/24": func() mmdbtype.Map {
			m := country("GB", "United Kingdom", "London")
			for k, v := range asn(20712, "Andrews & Arnold Ltd") {
				m[k] = v
			}
			return m
		}(),
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	split := OpenGeoIP(logger, countries, asns)
	t.Cleanup(func() { _ = split.Close() })
	one := OpenGeoIP(logger, combined)
	t.Cleanup(func() { _ = one.Close() })

	london := Geo{CountryCode: "GB", Country: "United Kingdom", City: "London", ASN: 20712, Org: "Andrews & Arnold Ltd"}
	tests := []struct {
		name string
		g    *GeoIP
		addr string
		want Geo
	}{
		{"split files merge", split, "81.2.69.160", london},
		{"combined file", one, "81.2.69.160", london},
		{"mapped v4", split, "::ffff:81.2.69.160", london},
		{"country only", split, "89.160.20.112", Geo{CountryCode: "SE", Country: "Sweden"}},
		{"ipv6", split, "2a02:c7f::1", Geo{CountryCode: "GB", Country: "United Kingdom"}},
		{"unknown", split, "8.8.8.8", Geo{}},
		{"private", split, "192.168.1.10", Geo{Local: true}},
		{"loopback", split, "127.0.0.1", Geo{Local: true}},
		{"cgnat tailnet", split, "100.101.0.7", Geo{Local: true}},
		{"link local v6", split, "fe80::1", Geo{Local: true}},
		{"ula", split, "fd00::1", Geo{Local: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.g.Lookup(netip.MustParseAddr(tt.addr)); got != tt.want {
				t.Fatalf("Lookup(%s) = %+v, want %+v", tt.addr, got, tt.want)
			}
		})
	}
	if got := split.Lookup(netip.Addr{}); got != (Geo{}) {
		t.Fatalf("Lookup(invalid) = %+v", got)
	}
}

func TestGeoIPMissingDatabaseDegrades(t *testing.T) {
	var logs bytes.Buffer
	garbage := filepath.Join(t.TempDir(), "garbage.mmdb")
	if err := os.WriteFile(garbage, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	g := OpenGeoIP(slog.New(slog.NewTextHandler(&logs, nil)), filepath.Join(t.TempDir(), "absent.mmdb"), garbage)
	for range 3 {
		if got := g.Lookup(netip.MustParseAddr("81.2.69.160")); got != (Geo{}) {
			t.Fatalf("Lookup = %+v, want empty", got)
		}
	}
	if n := strings.Count(logs.String(), "geoip database unavailable"); n != 2 {
		t.Fatalf("logged %d warnings, want one per database:\n%s", n, logs.String())
	}
}

func TestQuiet(t *testing.T) {
	var nets []config.Prefix
	for _, s := range []string{"100.64.0.0/10", "2001:db8::/32"} {
		var p config.Prefix
		if err := p.UnmarshalText([]byte(s)); err != nil {
			t.Fatal(err)
		}
		nets = append(nets, p)
	}
	tests := []struct {
		addr string
		want bool
	}{
		{"100.101.183.15", true},
		{"::ffff:100.64.0.1", true},
		{"2001:db8::5", true},
		{"100.128.0.1", false},
		{"81.2.69.160", false},
	}
	for _, tt := range tests {
		if got := Quiet(netip.MustParseAddr(tt.addr), nets); got != tt.want {
			t.Errorf("Quiet(%s) = %v, want %v", tt.addr, got, tt.want)
		}
	}
	if Quiet(netip.MustParseAddr("10.0.0.1"), nil) {
		t.Error("no quiet networks matched an address")
	}
}

func TestFlag(t *testing.T) {
	tests := map[string]string{"FR": "🇫🇷", "us": "🇺🇸", "": "", "F": "", "FRA": "", "F1": "", "É1": ""}
	for in, want := range tests {
		if got := Flag(in); got != want {
			t.Errorf("Flag(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzFlag(f *testing.F) {
	f.Add("FR")
	f.Add("\xff\xfe")
	f.Fuzz(func(t *testing.T, s string) {
		if got := Flag(s); got != "" && len([]rune(got)) != 2 {
			t.Fatalf("Flag(%q) = %q", s, got)
		}
	})
}
