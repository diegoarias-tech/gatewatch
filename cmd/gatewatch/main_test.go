package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/daemon"
	"github.com/diegoarias-tech/gatewatch/internal/system"
	"github.com/diegoarias-tech/gatewatch/internal/tui"
)

const (
	goodToken = "xoxb-good"
	channel   = "C0123456789"
)

type fakeRunner struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, line)
	if line == "systemctl is-active gatewatch.service" {
		return []byte("active\n"), nil
	}
	return nil, nil
}

type fakeSlack struct {
	t       *testing.T
	mu      sync.Mutex
	methods []string
}

func (f *fakeSlack) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	method := strings.TrimPrefix(r.URL.Path, "/")
	f.mu.Lock()
	f.methods = append(f.methods, method)
	f.mu.Unlock()
	if _, err := io.WriteString(w, slackReply(method, r.Header.Get("Authorization"))); err != nil {
		f.t.Errorf("fake Slack %s: %v", method, err)
	}
}

func slackReply(method, auth string) string {
	if auth != "Bearer "+goodToken {
		return `{"ok":false,"error":"invalid_auth"}`
	}
	switch method {
	case "auth.test":
		return `{"ok":true,"team":"Acme"}`
	case "conversations.info":
		return `{"ok":true,"channel":{"name":"ops-alerts","is_member":true}}`
	case "chat.postMessage":
		return `{"ok":true,"channel":"` + channel + `","ts":"1.0"}`
	default:
		return `{"ok":true}`
	}
}

func (f *fakeSlack) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...)
}

type harness struct {
	env    *env
	run    *fakeRunner
	slack  *fakeSlack
	stdout *bytes.Buffer
	stderr *bytes.Buffer
	vars   map[string]string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc/pam.d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc/pam.d/sshd"), []byte("session required pam_unix.so\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &harness{run: &fakeRunner{}, slack: &fakeSlack{t: t}, stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	srv := httptest.NewServer(h.slack)
	t.Cleanup(srv.Close)
	h.vars = map[string]string{apiURLEnv: srv.URL}
	h.env = &env{
		stdin:         strings.NewReader(""),
		stdout:        h.stdout,
		stderr:        h.stderr,
		getenv:        func(k string) string { return h.vars[k] },
		hostname:      func() (string, error) { return "web-1", nil },
		root:          root,
		run:           h.run,
		http:          srv.Client(),
		isRoot:        func() bool { return true },
		isTTY:         func() bool { return false },
		hasInterface:  func(string) bool { return false },
		theme:         tui.NewTheme(true, true),
		now:           func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
		activeTimeout: time.Second,
		daemonRun:     func(context.Context, daemon.Options) error { return nil },
		readStatus:    func(string) (daemon.Status, error) { return daemon.Status{}, daemon.ErrNeverRan },
	}
	return h
}

func (h *harness) exec(t *testing.T, stdin string, args ...string) int {
	t.Helper()
	h.stdout.Reset()
	h.stderr.Reset()
	h.env.stdin = strings.NewReader(stdin)
	return execute(t.Context(), h.env, args)
}

func setupArgs(extra ...string) []string {
	return append([]string{
		"setup", "--non-interactive", "--slack-mode", "bot", "--slack-channel", channel,
		"--slack-token-file", "-", "--output", "json",
	}, extra...)
}

func TestSetupRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name  string
		stdin string
		args  []string
	}{
		{"channel that is not an ID", goodToken, []string{"setup", "--non-interactive", "--slack-channel", "general", "--slack-token-file", "-"}},
		{"unknown mode", goodToken, []string{"setup", "--non-interactive", "--slack-mode", "email"}},
		{"bot without a token file", "", []string{"setup", "--non-interactive", "--slack-channel", channel}},
		{"empty token", "  \n", setupArgs()},
		{"unknown watch", goodToken, setupArgs("--watch", "logins,dns")},
		{"empty watch", goodToken, setupArgs("--watch", ",")},
		{"bad quiet network", goodToken, setupArgs("--quiet-network=10.0.0.0/33")},
		{"bad output", goodToken, append(setupArgs(), "--output", "yaml")},
		{"webhook without https", "http://hooks.example", []string{"setup", "--non-interactive", "--slack-mode", "webhook", "--slack-webhook-file", "-"}},
		{"webhook with a channel", "https://hooks.slack.com/x", []string{"setup", "--non-interactive", "--slack-mode", "webhook", "--slack-channel", channel, "--slack-webhook-file", "-"}},
		{"stray argument", goodToken, append(setupArgs(), "extra")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			if got := h.exec(t, tt.stdin, tt.args...); got != exitInvalid {
				t.Fatalf("exit = %d, want %d; stderr: %s", got, exitInvalid, h.stderr)
			}
			if calls := h.slack.called(); len(calls) != 0 {
				t.Errorf("Slack was called before validation finished: %v", calls)
			}
			assertNotInstalled(t, h)
		})
	}
}

func TestSetupNeedsRoot(t *testing.T) {
	h := newHarness(t)
	h.env.isRoot = func() bool { return false }
	if got := h.exec(t, goodToken, setupArgs()...); got != exitInvalid {
		t.Fatalf("exit = %d, want %d", got, exitInvalid)
	}
	assertNotInstalled(t, h)
}

func TestSetupInteractiveNeedsTerminal(t *testing.T) {
	h := newHarness(t)
	if got := h.exec(t, "", "setup"); got != exitInvalid {
		t.Fatalf("exit = %d, want %d", got, exitInvalid)
	}
	if !strings.Contains(h.stderr.String(), "--non-interactive") {
		t.Errorf("stderr does not point to --non-interactive: %s", h.stderr)
	}
}

func TestSetupSlackRejectedWritesNothing(t *testing.T) {
	h := newHarness(t)
	if got := h.exec(t, "xoxb-wrong", setupArgs()...); got != exitRejected {
		t.Fatalf("exit = %d, want %d; stderr: %s", got, exitRejected, h.stderr)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", h.stdout)
	}
	if strings.Contains(h.stderr.String(), "xoxb-wrong") {
		t.Error("stderr leaks the token")
	}
	assertNotInstalled(t, h)
}

func TestSetupInstallsAndIsIdempotent(t *testing.T) {
	h := newHarness(t)
	args := setupArgs("--watch", "logins,failures", "--quiet-network=10.0.0.0/8", "--host-name", "web-1", "--pam-hook")
	if got := h.exec(t, goodToken+"\n", args...); got != 0 {
		t.Fatalf("exit = %d; stderr: %s", got, h.stderr)
	}
	golden.RequireEqual(t, h.stdout.Bytes())

	secret := filepath.Join(h.env.root, "etc/gatewatch/credentials/slack-token")
	info, err := os.Stat(secret)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("secret mode = %v, want 0600", info.Mode().Perm())
	}
	if b, _ := os.ReadFile(secret); strings.TrimSpace(string(b)) != goodToken {
		t.Errorf("secret = %q", b)
	}
	dropIn, err := os.ReadFile(h.env.path(system.DefaultLayout().EnvDropIn))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dropIn), "Environment="+apiURLEnv+"="+h.vars[apiURLEnv]) {
		t.Errorf("drop-in = %q", dropIn)
	}
	if b, _ := os.ReadFile(filepath.Join(h.env.root, "etc/pam.d/sshd")); !strings.Contains(string(b), "gatewatch") {
		t.Errorf("PAM line missing: %q", b)
	}
	if strings.Contains(h.stderr.String(), goodToken) {
		t.Error("stderr leaks the token")
	}

	if got := h.exec(t, goodToken, args...); got != 0 {
		t.Fatalf("second exit = %d; stderr: %s", got, h.stderr)
	}
	var res setupResult
	if err := json.Unmarshal(h.stdout.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Changed {
		t.Error("an identical second run reported changed true")
	}
}

func TestSetupNoisyAlertsAreOptIn(t *testing.T) {
	tests := []struct {
		name   string
		extra  []string
		digest config.Duration
		spike  int
	}{
		{"off by default", nil, 0, 0},
		{"turned on", []string{"--failure-digest", "--spike-alert"}, config.OnDigestEvery, config.OnFailureSpike},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			if got := h.exec(t, goodToken, setupArgs(tt.extra...)...); got != 0 {
				t.Fatalf("exit = %d; stderr: %s", got, h.stderr)
			}
			cfg, err := config.Load(filepath.Join(h.env.root, "etc/gatewatch/config.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Alerts.DigestEvery != tt.digest || cfg.Alerts.FailureSpike != tt.spike {
				t.Errorf("digest %v spike %d, want %v and %d", cfg.Alerts.DigestEvery, cfg.Alerts.FailureSpike, tt.digest, tt.spike)
			}
		})
	}
}

func TestSetupWebhook(t *testing.T) {
	h := newHarness(t)
	args := []string{"setup", "--non-interactive", "--slack-mode", "webhook", "--slack-webhook-file", "-", "--output", "text"}
	if got := h.exec(t, "https://hooks.slack.com/services/T/B/x", args...); got != 0 {
		t.Fatalf("exit = %d; stderr: %s", got, h.stderr)
	}
	if _, err := os.Stat(filepath.Join(h.env.root, "etc/gatewatch/credentials/slack-webhook")); err != nil {
		t.Error(err)
	}
	if !strings.Contains(h.stdout.String(), "installed and running") {
		t.Errorf("stdout = %q", h.stdout)
	}
}

func TestTestPostsAndEdits(t *testing.T) {
	h := newHarness(t)
	if got := h.exec(t, goodToken, setupArgs()...); got != 0 {
		t.Fatalf("setup exit = %d; stderr: %s", got, h.stderr)
	}
	before := len(h.slack.called())
	if got := h.exec(t, "", "test"); got != 0 {
		t.Fatalf("test exit = %d; stderr: %s", got, h.stderr)
	}
	got := strings.Join(h.slack.called()[before:], ",")
	if got != "chat.postMessage,chat.update" {
		t.Errorf("calls = %s, want one post and one edit", got)
	}
}

func TestDoctorFailsWithoutInstall(t *testing.T) {
	h := newHarness(t)
	if got := h.exec(t, "", "doctor"); got != exitInvalid {
		t.Fatalf("exit = %d, want %d", got, exitInvalid)
	}
	if !strings.Contains(h.stdout.String(), "✗") {
		t.Errorf("no failed check printed: %s", h.stdout)
	}
}

func TestStatus(t *testing.T) {
	h := newHarness(t)
	started := h.env.now().Add(-2 * time.Hour)
	h.env.readStatus = func(string) (daemon.Status, error) {
		return daemon.Status{Version: "1.2.3", Started: started, Pending: 1}, nil
	}
	if got := h.exec(t, "", "status"); got != 0 {
		t.Fatalf("exit = %d; stderr: %s", got, h.stderr)
	}
	for _, want := range []string{"active", "1.2.3", "2h0m0s ago", "never"} {
		if !strings.Contains(h.stdout.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, h.stdout)
		}
	}
}

func TestUninstall(t *testing.T) {
	h := newHarness(t)
	if got := h.exec(t, goodToken, setupArgs()...); got != 0 {
		t.Fatalf("setup exit = %d; stderr: %s", got, h.stderr)
	}
	packaged := filepath.Join(h.env.root, "usr/lib/systemd/system/gatewatch.service")
	if err := os.MkdirAll(filepath.Dir(packaged), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packaged, []byte("[Unit]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := h.exec(t, "", "uninstall", "--purge"); got != exitInvalid {
		t.Fatalf("uninstall without a terminal or --yes: exit = %d, want %d", got, exitInvalid)
	}
	if got := h.exec(t, "", "uninstall", "--purge", "--yes"); got != 0 {
		t.Fatalf("exit = %d; stderr: %s", got, h.stderr)
	}
	for _, p := range []string{"etc/gatewatch", "etc/systemd/system/gatewatch.service.d"} {
		if _, err := os.Stat(filepath.Join(h.env.root, p)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists", p)
		}
	}
	if _, err := os.Stat(packaged); err != nil {
		t.Errorf("the packaged unit was removed: %v", err)
	}
	if !strings.Contains(h.stdout.String(), "remove it with") {
		t.Errorf("stdout = %q", h.stdout)
	}
}

func TestRunPassesDirectories(t *testing.T) {
	h := newHarness(t)
	h.vars["STATE_DIRECTORY"] = "/var/lib/gatewatch:/var/lib/other"
	var got daemon.Options
	h.env.daemonRun = func(_ context.Context, o daemon.Options) error { got = o; return nil }
	if code := h.exec(t, "", "run"); code != 0 {
		t.Fatalf("exit = %d; stderr: %s", code, h.stderr)
	}
	if got.StateDir != "/var/lib/gatewatch" || got.RuntimeDir != daemon.DefaultRuntimeDir || got.ConfigPath != "/etc/gatewatch/config.toml" {
		t.Errorf("options = %+v", got)
	}
}

func TestPAMHookAlwaysSucceeds(t *testing.T) {
	h := newHarness(t)
	h.vars["PAM_TYPE"], h.vars["PAM_SERVICE"] = "open_session", "sshd"
	if got := h.exec(t, "", "pam-hook", "--anything"); got != 0 {
		t.Fatalf("exit = %d", got)
	}
	if h.stdout.Len()+h.stderr.Len() != 0 {
		t.Errorf("pam-hook printed: %q %q", h.stdout, h.stderr)
	}
}

func TestVersion(t *testing.T) {
	h := newHarness(t)
	if got := h.exec(t, "", "version"); got != 0 {
		t.Fatalf("exit = %d", got)
	}
	for _, want := range []string{"version", "commit", "go1.", "/"} {
		if !strings.Contains(h.stdout.String(), want) {
			t.Errorf("version lacks %q: %s", want, h.stdout)
		}
	}
}

func assertNotInstalled(t *testing.T, h *harness) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(h.env.root, "etc/gatewatch")); !errors.Is(err, os.ErrNotExist) {
		t.Error("/etc/gatewatch was written")
	}
	if len(h.run.calls) != 0 {
		t.Errorf("commands ran: %v", h.run.calls)
	}
}
