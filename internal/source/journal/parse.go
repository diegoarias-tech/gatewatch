package journal

import (
	"net/netip"
	"strconv"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Parse turns one journal message from a known identifier into an event; ok is false when the message is not one gatewatch reports.
func Parse(identifier, msg string) (ev event.Event, ok bool) {
	msg = strings.TrimSpace(msg)
	switch identifier {
	case "sshd", "sshd-session", "sshd-auth":
		ev, ok = parseSSHD(msg)
		ev.Service = "sshd"
	case "sudo":
		ev, ok = parseSudo(msg)
		ev.Service = "sudo"
	case "su":
		ev, ok = parseSu(msg)
		ev.Service = "su"
	case "useradd", "usermod", "userdel", "groupadd", "groupmod", "groupdel", "gpasswd", "passwd", "chpasswd", "chage":
		ev, ok = parseAccount(msg)
		ev.Service = identifier
	}
	if !ok {
		return event.Event{}, false
	}
	return ev, true
}

func remote(host, port string) netip.AddrPort {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.AddrPort{}
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPortFrom(addr.Unmap(), 0)
	}
	return netip.AddrPortFrom(addr.Unmap(), uint16(p))
}

// pamFields reads the key=value pairs of a pam_unix "authentication failure;" line.
func pamFields(msg string) map[string]string {
	_, rest, found := strings.Cut(msg, ";")
	if !found {
		return nil
	}
	fields := make(map[string]string)
	for f := range strings.FieldsSeq(rest) {
		if k, v, ok := strings.Cut(f, "="); ok {
			fields[k] = v
		}
	}
	return fields
}
