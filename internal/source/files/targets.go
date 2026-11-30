package files

import (
	"path"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// CategorySSHConfig is the Service of a change to sshd's configuration.
const CategorySSHConfig = "ssh_config"

const (
	categorySSHKeys  = "ssh_keys"
	categoryAccounts = "accounts"
	categorySudoers  = "sudoers"
	categoryPAM      = "pam"
	categoryPreload  = "preload"
	categoryHostKeys = "host_keys"
	categorySystemd  = "systemd"
	categoryCron     = "cron"
	categoryAt       = "at"
	categoryLinger   = "linger"
	categoryExtra    = event.ExtraPath
)

// target is a watched file, or a directory whose direct entries are watched.
type target struct {
	path     string
	category string
	dir      bool
	match    string
	// account owns the file; namedByAccount means each entry of the directory is named after its account.
	account        string
	namedByAccount bool
}

var fixedTargets = []target{
	{path: "/etc/passwd", category: categoryAccounts},
	{path: "/etc/shadow", category: categoryAccounts},
	{path: "/etc/group", category: categoryAccounts},
	{path: "/etc/gshadow", category: categoryAccounts},
	{path: "/etc/sudoers", category: categorySudoers},
	{path: "/etc/sudoers.d", category: categorySudoers, dir: true},
	{path: "/etc/ssh/sshd_config", category: CategorySSHConfig},
	{path: "/etc/ssh/sshd_config.d", category: CategorySSHConfig, dir: true},
	{path: "/etc/ssh", category: categoryHostKeys, dir: true, match: "ssh_host_*_key.pub"},
	{path: "/etc/pam.d", category: categoryPAM, dir: true},
	{path: "/etc/ld.so.preload", category: categoryPreload},
	{path: "/etc/systemd/system", category: categorySystemd, dir: true},
	{path: "/etc/crontab", category: categoryCron},
	{path: "/etc/cron.d", category: categoryCron, dir: true},
	{path: "/etc/cron.hourly", category: categoryCron, dir: true},
	{path: "/etc/cron.daily", category: categoryCron, dir: true},
	{path: "/etc/cron.weekly", category: categoryCron, dir: true},
	{path: "/etc/cron.monthly", category: categoryCron, dir: true},
	{path: "/var/spool/cron", category: categoryCron, dir: true},
	{path: "/var/spool/cron/crontabs", category: categoryCron, dir: true, namedByAccount: true},
	{path: "/var/spool/at", category: categoryAt, dir: true},
	{path: "/var/spool/cron/atjobs", category: categoryAt, dir: true},
	{path: "/var/lib/systemd/linger", category: categoryLinger, dir: true, namedByAccount: true},
}

// buildTargets lists every watched path for the given login accounts, extra paths and systemd .wants directories.
func buildTargets(accounts []account, extra, wants []string) []target {
	ts := append([]target(nil), fixedTargets...)
	for _, w := range wants {
		ts = append(ts, target{path: w, category: categorySystemd, dir: true})
	}
	for _, a := range accounts {
		ts = append(ts,
			target{path: path.Join(a.home, ".ssh/authorized_keys"), category: categorySSHKeys, account: a.name},
			target{path: path.Join(a.home, ".ssh/authorized_keys2"), category: categorySSHKeys, account: a.name},
		)
	}
	for _, p := range extra {
		ts = append(ts, target{path: path.Clean(p), category: categoryExtra})
	}
	return ts
}

// contentsHidden reports whether nothing about a file may be said beyond that it changed.
func contentsHidden(p string) bool {
	return p == "/etc/shadow" || p == "/etc/gshadow"
}

func isWantsDir(name string) bool {
	return strings.HasSuffix(name, ".wants") || strings.HasSuffix(name, ".requires")
}
