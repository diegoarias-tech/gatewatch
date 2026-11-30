package enrich

import (
	"net/netip"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Geo is the event model's place and network for an address.
type Geo = event.Geo

// Quiet reports whether addr falls in one of the configured quiet networks.
func Quiet(addr netip.Addr, networks []config.Prefix) bool {
	addr = addr.Unmap()
	for _, n := range networks {
		if n.Contains(addr) {
			return true
		}
	}
	return false
}

// Flag turns a two-letter ISO 3166 country code into its flag emoji, or returns "" for anything else.
func Flag(code string) string {
	if len(code) != 2 {
		return ""
	}
	var flag []rune
	for _, c := range code {
		switch {
		case c >= 'A' && c <= 'Z':
		case c >= 'a' && c <= 'z':
			c -= 'a' - 'A'
		default:
			return ""
		}
		flag = append(flag, 0x1F1E6+c-'A')
	}
	return string(flag)
}
