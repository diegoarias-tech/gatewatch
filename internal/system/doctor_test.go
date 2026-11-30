package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/diegoarias-tech/gatewatch/internal/config"
)

func healthyHost(t *testing.T) Doctor {
	t.Helper()
	in, run, _ := newInstaller(t)
	if _, err := in.Install(context.Background(), testPlan(true)); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, in.Root, "etc/os-release", "ID=ubuntu\nVERSION_ID=24.04\n", 0o644)
	writeTestFile(t, in.Root, "usr/lib/systemd/system/ssh.socket", "", 0o644)
	writeTestFile(t, in.Root, "etc/group", "root:x:0:\nsystemd-journal:x:101:\n", 0o644)
	writeTestFile(t, in.Root, "usr/share/gatewatch/dbip-country-lite.mmdb", "db", 0o644)
	writeTestFile(t, in.Root, "usr/share/gatewatch/dbip-asn-lite.mmdb", "db", 0o644)
	if err := os.MkdirAll(filepath.Join(in.Root, "var/log/journal"), 0o755); err != nil {
		t.Fatal(err)
	}
	run.outputs["systemctl is-active ssh.socket"] = "active\n"
	run.outputs["timedatectl show --property=NTPSynchronized --value"] = "yes\n"
	return Doctor{Root: in.Root, Run: run, Slack: func(context.Context, config.Config) error { return nil }}
}

func statuses(checks []Check) map[string]Status {
	m := make(map[string]Status, len(checks))
	for _, c := range checks {
		m[c.Name] = c.Status
	}
	return m
}

func TestDoctorHealthy(t *testing.T) {
	checks := healthyHost(t).Checks(context.Background())
	if len(checks) != 9 {
		t.Fatalf("ran %d checks, want 9", len(checks))
	}
	for _, c := range checks {
		if c.Status != OK {
			t.Errorf("%s = %s: %s", c.Name, c.Status, c.Detail)
		}
	}
}

func TestDoctorFindsProblems(t *testing.T) {
	tests := []struct {
		name    string
		breakIt func(*testing.T, *Doctor)
		check   string
		want    Status
	}{
		{"unit down", func(t *testing.T, d *Doctor) {
			fakeRun(t, d).outputs["systemctl is-active gatewatch.service"] = "inactive"
		}, "gatewatch is running", Fail},
		{"secret readable", func(t *testing.T, d *Doctor) {
			if err := os.Chmod(filepath.Join(d.Root, "etc/gatewatch/credentials/slack-token"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "Slack secret is set, with mode 0600", Fail},
		{"secret missing", func(t *testing.T, d *Doctor) {
			if err := os.Remove(filepath.Join(d.Root, "etc/gatewatch/credentials/slack-token")); err != nil {
				t.Fatal(err)
			}
		}, "Slack secret is set, with mode 0600", Fail},
		{"journalctl fails", func(t *testing.T, d *Doctor) {
			fakeRun(t, d).errs = map[string]error{"journalctl --quiet -n 1": errors.New("exit status 1")}
		}, "the service can read the journal", Fail},
		{"no journal group", func(t *testing.T, d *Doctor) {
			writeTestFile(t, d.Root, "etc/group", "root:x:0:\n", 0o644)
		}, "the service can read the journal", Fail},
		{"volatile journal", func(t *testing.T, d *Doctor) {
			if err := os.Remove(filepath.Join(d.Root, "var/log/journal")); err != nil {
				t.Fatal(err)
			}
		}, "the service can read the journal", Warn},
		{"ssh down", func(t *testing.T, d *Doctor) {
			fakeRun(t, d).outputs["systemctl is-active ssh.socket"] = "inactive"
		}, "SSH server unit found", Warn},
		{"no geoip", func(t *testing.T, d *Doctor) {
			if err := os.Remove(filepath.Join(d.Root, "usr/share/gatewatch/dbip-asn-lite.mmdb")); err != nil {
				t.Fatal(err)
			}
		}, "GeoIP databases present", Warn},
		{"pam line gone", func(t *testing.T, d *Doctor) {
			writeTestFile(t, d.Root, "etc/pam.d/sshd", sshdPAM, 0o644)
		}, "PAM session hook present", Fail},
		{"clock drift", func(t *testing.T, d *Doctor) {
			fakeRun(t, d).outputs["timedatectl show --property=NTPSynchronized --value"] = "no"
		}, "clock is synchronized", Warn},
		{"slack refuses", func(_ *testing.T, d *Doctor) {
			d.Slack = func(context.Context, config.Config) error { return errors.New("invalid_auth") }
		}, "Slack accepts the secret", Fail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := healthyHost(t)
			tt.breakIt(t, &d)
			checks := d.Checks(context.Background())
			if got := statuses(checks)[tt.check]; got != tt.want {
				t.Fatalf("%s = %s, want %s", tt.check, got, tt.want)
			}
			for _, c := range checks {
				if c.Status != OK && c.Fix == "" {
					t.Errorf("%s has no fix", c.Name)
				}
			}
		})
	}
}

func TestDoctorBrokenConfigSkipsDependentChecks(t *testing.T) {
	d := healthyHost(t)
	writeTestFile(t, d.Root, "etc/gatewatch/config.toml", "nonsense = [", 0o644)
	got := statuses(d.Checks(context.Background()))
	if got["configuration is valid"] != Fail {
		t.Fatal("broken config passed")
	}
	for _, name := range []string{"Slack secret is set, with mode 0600", "GeoIP databases present", "Slack accepts the secret"} {
		if _, ran := got[name]; ran {
			t.Errorf("%s ran on a broken config", name)
		}
	}
}
