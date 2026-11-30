package system

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/config"
)

const sshdPAM = "@include common-auth\nsession required pam_loginuid.so\n"

func testPlan(pam bool) Plan {
	cfg := config.Default()
	cfg.Host.Name = "web-1"
	cfg.Slack.Channel = "C0123456789"
	cfg.Watch.PAM = pam
	return Plan{Config: cfg, Secret: "xoxb-test\n"}
}

func newInstaller(t *testing.T) (Installer, *fakeRunner, *[]Step) {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "etc/pam.d/sshd", sshdPAM, 0o644)
	run := &fakeRunner{outputs: map[string]string{"systemctl is-active gatewatch.service": "active\n"}}
	var steps []Step
	in := Installer{Root: root, Run: run, Progress: func(s Step) { steps = append(steps, s) }, PollEvery: time.Millisecond}
	return in, run, &steps
}

func assertFile(t *testing.T, path, want string, mode os.FileMode) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Errorf("%s = %q, want %q", path, b, want)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != mode {
		t.Errorf("%s mode = %o, want %o", path, fi.Mode().Perm(), mode)
	}
}

func TestInstallWritesEveryFile(t *testing.T) {
	in, run, steps := newInstaller(t)
	changed, err := in.Install(context.Background(), testPlan(true))
	if err != nil || !changed {
		t.Fatalf("Install = %v, %v", changed, err)
	}
	cfg, err := config.Load(filepath.Join(in.Root, "etc/gatewatch/config.toml"))
	if err != nil || cfg.Host.Name != "web-1" {
		t.Fatalf("config round trip: %+v, %v", cfg.Host, err)
	}
	fi, _ := os.Stat(filepath.Join(in.Root, "etc/gatewatch/config.toml"))
	if fi.Mode().Perm() != 0o644 {
		t.Errorf("config mode %o", fi.Mode().Perm())
	}
	dir, _ := os.Stat(filepath.Join(in.Root, "etc/gatewatch/credentials"))
	if dir.Mode().Perm() != 0o700 {
		t.Errorf("credentials dir mode %o", dir.Mode().Perm())
	}
	assertFile(t, filepath.Join(in.Root, "etc/gatewatch/credentials/slack-token"), "xoxb-test\n", 0o600)
	assertFile(t, filepath.Join(in.Root, "etc/systemd/system/gatewatch.service"), UnitFile(), 0o644)
	assertFile(t, filepath.Join(in.Root, "etc/systemd/system/gatewatch.service.d/credentials.conf"),
		"[Service]\nLoadCredential=slack-token:/etc/gatewatch/credentials/slack-token\n", 0o644)
	assertFile(t, filepath.Join(in.Root, "etc/pam.d/sshd"), sshdPAM+"# gatewatch\n"+PAMLine+"\n", 0o644)

	wantCalls := []string{
		"systemctl daemon-reload",
		"systemctl enable gatewatch.service",
		"systemctl restart gatewatch.service",
		"systemctl is-active gatewatch.service",
	}
	if got := run.Calls(); !slices.Equal(got, wantCalls) {
		t.Errorf("calls = %q, want %q", got, wantCalls)
	}
	if len(*steps) != 9 {
		t.Errorf("reported %d steps, want 9", len(*steps))
	}
}

func TestInstallIsIdempotent(t *testing.T) {
	in, run, steps := newInstaller(t)
	if _, err := in.Install(context.Background(), testPlan(true)); err != nil {
		t.Fatal(err)
	}
	run.calls, *steps = nil, nil
	changed, err := in.Install(context.Background(), testPlan(true))
	if err != nil || changed {
		t.Fatalf("second Install = %v, %v", changed, err)
	}
	for _, s := range *steps {
		if s.Changed {
			t.Errorf("step %q changed on a second run", s.Name)
		}
	}
	want := []string{"systemctl enable --now gatewatch.service", "systemctl is-active gatewatch.service"}
	if got := run.Calls(); !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	b, _ := os.ReadFile(filepath.Join(in.Root, "etc/pam.d/sshd"))
	if n := strings.Count(string(b), PAMLine); n != 1 {
		t.Errorf("PAM line appears %d times", n)
	}
}

func TestInstallSwitchesSlackMode(t *testing.T) {
	in, _, _ := newInstaller(t)
	if _, err := in.Install(context.Background(), testPlan(true)); err != nil {
		t.Fatal(err)
	}
	p := testPlan(false)
	p.Config.Slack = config.Slack{Mode: config.ModeWebhook}
	p.Secret = "https://hooks.slack.com/services/T/B/x"
	if _, err := in.Install(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(in.Root, "etc/gatewatch/credentials/slack-token")) {
		t.Error("the old bot token is still on disk")
	}
	assertFile(t, filepath.Join(in.Root, "etc/gatewatch/credentials/slack-webhook"), p.Secret+"\n", 0o600)
	assertFile(t, filepath.Join(in.Root, "etc/pam.d/sshd"), sshdPAM, 0o644)
}

func TestInstallSkipsUnitWhenPackaged(t *testing.T) {
	in, _, _ := newInstaller(t)
	writeTestFile(t, in.Root, "usr/lib/systemd/system/gatewatch.service", UnitFile(), 0o644)
	if _, err := in.Install(context.Background(), testPlan(false)); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(in.Root, "etc/systemd/system/gatewatch.service")) {
		t.Error("wrote a local unit over the packaged one")
	}
}

func TestInstallRejects(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Plan)
	}{
		{"invalid config", func(p *Plan) { p.Config.Slack.Channel = "general" }},
		{"empty secret", func(p *Plan) { p.Secret = "  " }},
		{"unknown mode", func(p *Plan) { p.Config.Slack.Mode = "email" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, run, _ := newInstaller(t)
			p := testPlan(false)
			tt.edit(&p)
			if _, err := in.Install(context.Background(), p); err == nil {
				t.Fatal("want an error")
			}
			if len(run.Calls()) != 0 || exists(filepath.Join(in.Root, "etc/gatewatch")) {
				t.Error("a rejected plan touched the host")
			}
		})
	}
}

func TestInstallReportsFailedUnit(t *testing.T) {
	in, run, _ := newInstaller(t)
	run.outputs["systemctl is-active gatewatch.service"] = "failed\n"
	if _, err := in.Install(context.Background(), testPlan(false)); err == nil || !strings.Contains(err.Error(), "journalctl") {
		t.Fatalf("err = %v", err)
	}
	run.outputs["systemctl is-active gatewatch.service"] = "activating\n"
	in.ActiveTimeout = 20 * time.Millisecond
	if _, err := in.Install(context.Background(), testPlan(false)); err == nil {
		t.Fatal("want a timeout")
	}
}

func TestUninstall(t *testing.T) {
	for _, purge := range []bool{false, true} {
		in, run, _ := newInstaller(t)
		if _, err := in.Install(context.Background(), testPlan(true)); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, in.Root, "var/lib/private/gatewatch/cursor", "c", 0o600)
		run.calls = nil
		changed, err := in.Uninstall(context.Background(), purge)
		if err != nil || !changed {
			t.Fatalf("Uninstall(%v) = %v, %v", purge, changed, err)
		}
		assertFile(t, filepath.Join(in.Root, "etc/pam.d/sshd"), sshdPAM, 0o644)
		for _, p := range []string{"etc/systemd/system/gatewatch.service", "etc/systemd/system/gatewatch.service.d"} {
			if exists(filepath.Join(in.Root, p)) {
				t.Errorf("purge=%v left %s", purge, p)
			}
		}
		for _, p := range []string{"etc/gatewatch/config.toml", "etc/gatewatch/credentials", "var/lib/private/gatewatch"} {
			if exists(filepath.Join(in.Root, p)) == purge {
				t.Errorf("purge=%v: %s exists = %v", purge, p, !purge)
			}
		}
		want := []string{"systemctl disable --now gatewatch.service", "systemctl daemon-reload"}
		if got := run.Calls(); !slices.Equal(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
		run.calls = nil
		if changed, err := in.Uninstall(context.Background(), purge); err != nil || changed {
			t.Errorf("second Uninstall(%v) = %v, %v", purge, changed, err)
		}
	}
}

func TestPAMLineEdits(t *testing.T) {
	tests := []struct{ name, in, with, without string }{
		{"empty", "", "# gatewatch\n" + PAMLine + "\n", ""},
		{"no trailing newline", "auth x", "auth x\n# gatewatch\n" + PAMLine + "\n", "auth x\n"},
		{"already there", "a\n# gatewatch\n" + PAMLine + "\nb\n", "a\n# gatewatch\n" + PAMLine + "\nb\n", "a\nb\n"},
		{"unmarked line", PAMLine + "\n", PAMLine + "\n", ""},
		{"lone marker kept", "# gatewatch\nauth x\n", "# gatewatch\nauth x\n# gatewatch\n" + PAMLine + "\n", "# gatewatch\nauth x\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := withPAMLine(tt.in); got != tt.with {
				t.Errorf("with = %q, want %q", got, tt.with)
			}
			if got := withoutPAMLine(tt.with); got != tt.without {
				t.Errorf("without = %q, want %q", got, tt.without)
			}
		})
	}
}

func FuzzPAMLineRoundTrip(f *testing.F) {
	f.Add(sshdPAM)
	f.Add("# gatewatch\n")
	f.Fuzz(func(t *testing.T, conf string) {
		with := withPAMLine(conf)
		if strings.Count(with, PAMLine) < 1 || withPAMLine(with) != with {
			t.Fatalf("withPAMLine is not idempotent on %q", conf)
		}
		if hasPAMLine(withoutPAMLine(with)) {
			t.Fatalf("withoutPAMLine left the line in %q", with)
		}
	})
}

func TestInstallEnvironmentDropIn(t *testing.T) {
	in, run, _ := newInstaller(t)
	p := testPlan(false)
	p.Env = map[string]string{"GATEWATCH_SLACK_API_URL": "http://127.0.0.1:9/api/"}
	if _, err := in.Install(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	dropIn := filepath.Join(in.Root, "etc/systemd/system/gatewatch.service.d/environment.conf")
	assertFile(t, dropIn, "[Service]\nEnvironment=GATEWATCH_SLACK_API_URL=http://127.0.0.1:9/api/\n", 0o644)

	run.calls = nil
	p.Env = nil
	if changed, err := in.Install(context.Background(), p); err != nil || !changed {
		t.Fatalf("Install without env = %v, %v", changed, err)
	}
	if exists(dropIn) {
		t.Error("the environment drop-in is left after Env was emptied")
	}
	want := []string{
		"systemctl daemon-reload",
		"systemctl enable gatewatch.service",
		"systemctl restart gatewatch.service",
		"systemctl is-active gatewatch.service",
	}
	if got := run.Calls(); !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	p.Env = map[string]string{"GATEWATCH_SLACK_API_URL": "http://127.0.0.1:9/api/"}
	if _, err := in.Install(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Uninstall(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if exists(dropIn) {
		t.Error("Uninstall left the environment drop-in")
	}
}

func TestInstallStepsNameWhatInstallReports(t *testing.T) {
	in, _, steps := newInstaller(t)
	if _, err := in.Install(context.Background(), testPlan(true)); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range *steps {
		got = append(got, s.Name)
	}
	if want := InstallSteps(); !slices.Equal(got, want) {
		t.Errorf("reported %q, want %q", got, want)
	}
}
