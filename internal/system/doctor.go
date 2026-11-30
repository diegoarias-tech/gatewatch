package system

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/config"
)

// Status is the verdict of one check.
type Status int

// Check verdicts from best to worst.
const (
	OK Status = iota
	Warn
	Fail
)

func (s Status) String() string {
	switch s {
	case OK:
		return "ok"
	case Warn:
		return "warn"
	}
	return "fail"
}

// Check is one doctor finding, with a one-line fix when it is not OK.
type Check struct {
	Name   string
	Status Status
	Detail string
	Fix    string
}

// Doctor checks an installed gatewatch under Root.
type Doctor struct {
	Root string
	Run  Runner
	// Slack, when set, checks that the stored secret can post; it runs only once the config loads.
	Slack func(ctx context.Context, cfg config.Config) error
}

// Checks runs every check in order and never stops at the first failure.
func (d Doctor) Checks(ctx context.Context) []Check {
	checks := []Check{d.unitActive(ctx)}
	cfg, cfgCheck := d.config()
	checks = append(checks, cfgCheck)
	if cfgCheck.Status == OK {
		checks = append(checks, d.credentials(cfg))
	}
	checks = append(checks, CheckJournal(ctx, d.Root, d.Run), d.sshUnit(ctx))
	if cfgCheck.Status == OK {
		checks = append(checks, d.geoIP(cfg))
	}
	if cfgCheck.Status == OK && cfg.Watch.PAM {
		checks = append(checks, d.pamLine())
	}
	checks = append(checks, d.clock(ctx))
	if d.Slack != nil && cfgCheck.Status == OK {
		checks = append(checks, d.slack(ctx, cfg))
	}
	return checks
}

func (d Doctor) path(p string) string { return filepath.Join(d.Root, p) }

func (d Doctor) output(ctx context.Context, name string, args ...string) string {
	out, _ := d.Run.Run(ctx, name, args...)
	return strings.TrimSpace(string(out))
}

func (d Doctor) unitActive(ctx context.Context) Check {
	c := Check{Name: "gatewatch is running"}
	if state := d.output(ctx, "systemctl", "is-active", UnitName); state != "active" {
		c.Status, c.Detail = Fail, fmt.Sprintf("%s is %q", UnitName, state)
		c.Fix = "journalctl -u " + UnitName + " -n 50, then systemctl restart " + UnitName
	}
	return c
}

func (d Doctor) config() (config.Config, Check) {
	c := Check{Name: "configuration is valid"}
	cfg, err := config.Load(d.path(config.DefaultPath))
	if err != nil {
		c.Status, c.Detail, c.Fix = Fail, err.Error(), "run gatewatch setup again"
	}
	return cfg, c
}

func (d Doctor) credentials(cfg config.Config) Check {
	c := Check{Name: "Slack secret is set, with mode 0600"}
	name, err := SecretName(cfg.Slack.Mode)
	if err != nil {
		c.Status, c.Detail, c.Fix = Fail, err.Error(), "run gatewatch setup again"
		return c
	}
	dir := d.path(config.CredentialDir)
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		c.Status, c.Detail, c.Fix = Fail, config.CredentialDir+" is missing or not 0700", "chmod 0700 "+config.CredentialDir
		return c
	}
	fi, err := os.Stat(filepath.Join(dir, name))
	switch {
	case err != nil:
		c.Status, c.Detail, c.Fix = Fail, name+" is missing", "run gatewatch setup again"
	case fi.Mode().Perm() != 0o600:
		c.Status, c.Detail = Fail, fmt.Sprintf("%s is %o, not 600", name, fi.Mode().Perm())
		c.Fix = "chmod 0600 " + config.CredentialDir + "/" + name
	case fi.Size() == 0:
		c.Status, c.Detail, c.Fix = Fail, name+" is empty", "run gatewatch setup again"
	}
	return c
}

// CheckJournal reports whether journalctl answers and the service can read a persistent journal under root.
func CheckJournal(ctx context.Context, root string, run Runner) Check {
	c := Check{Name: "the service can read the journal"}
	if out, err := run.Run(ctx, "journalctl", "--quiet", "-n", "1"); err != nil {
		c.Status, c.Detail = Fail, strings.TrimSpace(fmt.Sprintf("journalctl: %v: %s", err, out))
		c.Fix = "install systemd's journal (journalctl)"
		return c
	}
	if !groupExists(filepath.Join(root, "etc/group"), "systemd-journal") {
		c.Status, c.Detail = Fail, "no systemd-journal group, so SupplementaryGroups= cannot grant journal access"
		c.Fix = "install systemd's journal (journalctl) and reinstall gatewatch"
		return c
	}
	if !exists(filepath.Join(root, "var/log/journal")) {
		c.Status, c.Detail = Warn, "the journal is volatile, so events before a reboot are lost"
		c.Fix = "mkdir -p /var/log/journal && systemctl restart systemd-journald"
	}
	return c
}

func groupExists(path, group string) bool {
	f, err := os.Open(path) //nolint:gosec // G304: the group file under the host root
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if name, _, _ := strings.Cut(sc.Text(), ":"); name == group {
			return true
		}
	}
	return false
}

func (d Doctor) sshUnit(ctx context.Context) Check {
	c := Check{Name: "SSH server unit found"}
	distro, err := DetectDistro(d.Root)
	if err != nil {
		c.Status, c.Detail, c.Fix = Fail, err.Error(), "see the supported systems in the README"
		return c
	}
	u := SSHUnitFor(d.Root, distro)
	units := []string{u.Service}
	if u.Socket != "" {
		units = append([]string{u.Socket}, units...)
	}
	for _, unit := range units {
		if d.output(ctx, "systemctl", "is-active", unit) == "active" {
			c.Detail = unit
			return c
		}
	}
	c.Status, c.Detail = Warn, strings.Join(units, " and ")+" not active"
	c.Fix = "systemctl enable --now " + units[0]
	return c
}

func (d Doctor) geoIP(cfg config.Config) Check {
	c := Check{Name: "GeoIP databases present"}
	if len(cfg.GeoIP.Databases) == 0 {
		c.Status, c.Detail, c.Fix = Warn, "geoip.databases is empty, so alerts carry no location", "set geoip.databases in "+config.DefaultPath
		return c
	}
	var missing []string
	for _, p := range cfg.GeoIP.Databases {
		if !exists(d.path(p)) {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		c.Status, c.Detail = Warn, strings.Join(missing, " and ")+" missing, so alerts carry less about where an address is"
		c.Fix = "reinstall the gatewatch package, which ships the databases"
	}
	return c
}

func (d Doctor) pamLine() Check {
	c := Check{Name: "PAM session hook present"}
	b, err := os.ReadFile(d.path(DefaultLayout().PAM))
	switch {
	case err != nil:
		c.Status, c.Detail, c.Fix = Fail, err.Error(), "install OpenSSH, then run gatewatch setup again"
	case !hasPAMLine(string(b)):
		c.Status, c.Detail, c.Fix = Fail, "the gatewatch line is missing from /etc/pam.d/sshd", "run gatewatch setup again"
	}
	return c
}

func (d Doctor) clock(ctx context.Context) Check {
	c := Check{Name: "clock is synchronized"}
	if v := d.output(ctx, "timedatectl", "show", "--property=NTPSynchronized", "--value"); v != "yes" {
		c.Status, c.Detail, c.Fix = Warn, "the clock is not synchronized, so event times may be wrong", "timedatectl set-ntp true"
	}
	return c
}

func (d Doctor) slack(ctx context.Context, cfg config.Config) Check {
	c := Check{Name: "Slack accepts the secret"}
	if err := d.Slack(ctx, cfg); err != nil {
		c.Status, c.Detail, c.Fix = Fail, err.Error(), "run gatewatch setup again with a fresh token or webhook"
		if errors.Is(err, context.DeadlineExceeded) {
			c.Fix = "check that this host can reach slack.com on port 443"
		}
	}
	return c
}
