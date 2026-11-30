package rules

import (
	"fmt"
	"path"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Reasons the rules give for a severity, exported so renderers and their fixtures use the same words.
const (
	ReasonFirstFromCountry  = "first login from this country"
	ReasonFirstFromNetwork  = "first login from this network"
	ReasonFirstFromAddress  = "first login from this address"
	ReasonPasswordOnKeyOnly = "password login on a host that only allows keys"
	ReasonKeyInSession      = "a new key was added to authorized_keys during this session"
	ReasonAccountChange     = "an account or group changed"
	ReasonUncleanBoot       = "the host restarted without a clean shutdown"
	ReasonPreload           = "a change to /etc/ld.so.preload, which loads code into every program"
)

// ReasonPriorFailures explains a login that follows n failed attempts from the same address.
func ReasonPriorFailures(n int) string {
	return fmt.Sprintf("%d failed %s from this address in the last 15 minutes", n, plural(n, "attempt", "attempts"))
}

// ReasonFailureSpike explains a burst of n failed logins.
func ReasonFailureSpike(n int) string {
	return fmt.Sprintf("%d failed logins in the last minute", n)
}

// ReasonPrivilegeRefused explains a sudo or su refusal.
func ReasonPrivilegeRefused(service, user string) string {
	return fmt.Sprintf("%s refused for %s", service, user)
}

// ReasonKeyAdded explains a new key in an authorized_keys file outside a session.
func ReasonKeyAdded(p string) string {
	return "a new key in " + p
}

// ReasonFileChange explains a change to a file only root can change.
func ReasonFileChange(p string) string {
	return "a change to " + p
}

// ReasonPackageUpdate explains watched files changed while a package manager ran.
func ReasonPackageUpdate(updater string) string {
	return fmt.Sprintf("changed while %s was installing packages", updater)
}

// ReasonPortOpen explains a new listening port.
func ReasonPortOpen(port uint16, proto string) string {
	return fmt.Sprintf("a new listening port %d/%s", port, proto)
}

var rootOnlyPrefixes = []string{
	"/etc/passwd", "/etc/shadow", "/etc/group", "/etc/gshadow", "/etc/sudoers",
	"/etc/ssh/", "/etc/pam.d/",
	"/etc/crontab", "/etc/cron.", "/var/spool/cron/", "/var/spool/at/",
	"/etc/systemd/system/", "/var/lib/systemd/linger/",
}

// rootOnly reports whether p is an account, sudoers, sshd, PAM, host key, cron, at, systemd unit or linger path.
func rootOnly(p string) bool {
	for _, prefix := range rootOnlyPrefixes {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func authorizedKeys(p string) bool {
	base := path.Base(p)
	return base == "authorized_keys" || base == "authorized_keys2"
}

// addsKey reports whether ev adds a key to an authorized_keys file; the files source says "added" whenever it does.
func addsKey(ev event.Event) bool {
	if !authorizedKeys(ev.Path) || ev.Change == event.ChangeRemoved || ev.Change == event.ChangePermissions {
		return false
	}
	return ev.Detail == "" || strings.Contains(ev.Detail, "added")
}

func classifyFile(ev event.Event) (sev event.Severity, reason string) {
	switch {
	case addsKey(ev):
		return event.Critical, ReasonKeyAdded(ev.Path)
	case ev.Path == "/etc/ld.so.preload":
		return event.Critical, ReasonPreload
	case authorizedKeys(ev.Path) || rootOnly(ev.Path):
		return event.High, ReasonFileChange(ev.Path)
	case ev.Service == event.ExtraPath:
		return event.Medium, ReasonFileChange(ev.Path)
	default:
		return event.Info, ""
	}
}
