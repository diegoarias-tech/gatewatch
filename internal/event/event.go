// Package event defines what gatewatch observes on a host and what it reports.
package event

import (
	"net/netip"
	"time"
)

// Kind names what happened.
type Kind string

// Event kinds the sources produce.
const (
	KindLogin Kind = "login"
	// KindLogout is the end of an SSH session, reported by sshd when the session closes.
	KindLogout           Kind = "logout"
	KindLoginFailure     Kind = "login_failure"
	KindPrivilegeGrant   Kind = "privilege_grant"
	KindPrivilegeFailure Kind = "privilege_failure"
	KindAccountChange    Kind = "account_change"
	KindFileChange       Kind = "file_change"
	KindPortOpen         Kind = "port_open"
	KindBoot             Kind = "boot"
	KindWatcher          Kind = "watcher"
)

// Change describes what happened to a watched path.
type Change string

// The ways a watched path can change between two snapshots.
const (
	ChangeCreated     Change = "created"
	ChangeModified    Change = "modified"
	ChangeRemoved     Change = "removed"
	ChangePermissions Change = "permissions"
)

// ExtraPath is the Service of a file change to a path the user listed in watch.extra_paths.
const ExtraPath = "extra"

// Boot details carried by a KindBoot event: how the previous boot ended.
const (
	BootClean   = "clean"
	BootUnclean = "unclean"
	BootUnknown = "unknown"
)

// Watcher lifecycle details carried by a KindWatcher event.
const (
	WatcherStarted       = "started"
	WatcherStopped       = "stopped"
	WatcherConfigChanged = "config_changed"
)

// Key is the public key an SSH session authenticated with.
type Key struct {
	Type        string
	Fingerprint string
}

// Event is one observation, produced by a source and never mutated after it is emitted.
type Event struct {
	Kind    Kind
	Time    time.Time
	Source  string
	Service string

	User string
	// UnknownUser marks a failed login for an account the host does not have; User is then empty.
	UnknownUser bool
	// Target is the account a privilege change targets, or the group an account change concerns.
	Target string
	Remote netip.AddrPort
	Method string
	Key    Key
	TTY    string
	PID    int

	Path   string
	Change Change

	Port    uint16
	Proto   string
	Process string

	// Detail is a short, already-sanitized phrase; it never carries secrets, command arguments or file contents.
	Detail string

	// Updater is the package manager that was running when a watched file changed, such as dpkg or pacman.
	Updater string
	// Packages lists what that package manager installed, upgraded or removed around the change, as "name version, name version".
	Packages string

	// Cursor lets a source resume where it stopped, such as a journal cursor.
	Cursor string
}
