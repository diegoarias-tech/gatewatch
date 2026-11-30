package ports

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"
)

const (
	stateListen = "0A"
	stateClose  = "07"
)

// Socket is one exposed socket read from /proc/net.
type Socket struct {
	Proto string
	Addr  netip.AddrPort
	Inode uint64
}

// Parse reads a /proc/net/{tcp,tcp6,udp,udp6} table and returns its listening TCP or bound UDP sockets on non-loopback addresses.
func Parse(r io.Reader, proto string) ([]Socket, error) {
	want := stateListen
	if proto == "udp" {
		want = stateClose
	}
	var out []Socket
	sc := bufio.NewScanner(r)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		f := strings.Fields(sc.Text())
		if len(f) < 10 {
			continue
		}
		if f[3] != want {
			continue
		}
		addr, err := parseAddr(f[1])
		if err != nil {
			return nil, fmt.Errorf("parse local address %q: %w", f[1], err)
		}
		if addr.Addr().IsLoopback() {
			continue
		}
		inode, err := strconv.ParseUint(f[9], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse inode %q: %w", f[9], err)
		}
		out = append(out, Socket{Proto: proto, Addr: addr, Inode: inode})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read table: %w", err)
	}
	return out, nil
}

// parseAddr decodes "0100007F:0016"; the kernel prints each 32-bit word in host order, little-endian on every supported target.
func parseAddr(s string) (netip.AddrPort, error) {
	host, portHex, ok := strings.Cut(s, ":")
	if !ok {
		return netip.AddrPort{}, fmt.Errorf("missing port")
	}
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("port: %w", err)
	}
	raw, err := hex.DecodeString(host)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("host: %w", err)
	}
	if len(raw) != 4 && len(raw) != 16 {
		return netip.AddrPort{}, fmt.Errorf("host has %d bytes", len(raw))
	}
	b := make([]byte, len(raw))
	for i := 0; i < len(raw); i += 4 {
		binary.BigEndian.PutUint32(b[i:], binary.LittleEndian.Uint32(raw[i:]))
	}
	addr, _ := netip.AddrFromSlice(b)
	return netip.AddrPortFrom(addr.Unmap(), uint16(port)), nil
}
