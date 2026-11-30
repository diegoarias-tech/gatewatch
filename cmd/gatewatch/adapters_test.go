package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/diegoarias-tech/gatewatch/internal/notify"
	"github.com/diegoarias-tech/gatewatch/internal/system"
	"github.com/diegoarias-tech/gatewatch/internal/tui"
)

func writeFile(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPreflightKeyOnly(t *testing.T) {
	tests := []struct {
		name     string
		sshd     string
		ok, warn bool
	}{
		{"passwords off", "PasswordAuthentication no\nKbdInteractiveAuthentication no\n", true, false},
		{"passwords on", "PasswordAuthentication yes\n", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			writeFile(t, h.env.root, "etc/ssh/sshd_config", tt.sshd)
			r := preflight{e: h.env}.keyOnly(t.Context())
			if r.OK != tt.ok || r.Warn != tt.warn {
				t.Errorf("result = %+v", r)
			}
		})
	}
}

func TestPreflightChecksRun(t *testing.T) {
	h := newHarness(t)
	writeFile(t, h.env.root, "etc/os-release", "ID=debian\nVERSION_ID=13\nPRETTY_NAME=\"Debian GNU/Linux 13\"\n")
	for _, c := range (preflight{e: h.env}).Checks() {
		if c.Run(t.Context()).Detail == "" {
			t.Errorf("%s has no detail", c.Name)
		}
	}
}

func TestVerifier(t *testing.T) {
	h := newHarness(t)
	s := tui.DefaultSettings()
	s.Channel, s.Secret = channel, goodToken
	ws, err := (verifier{e: h.env}).Verify(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if want := (tui.Workspace{Team: "Acme", Channel: "ops-alerts"}); ws != want {
		t.Errorf("workspace = %+v, want %+v", ws, want)
	}
	if err := (verifier{e: h.env}).SendTest(context.Background(), s); err != nil {
		t.Fatalf("SendTest: %v", err)
	}
	s.Secret = "xoxb-wrong"
	if _, err := (verifier{e: h.env}).Verify(t.Context(), s); err == nil || errors.Is(err, notify.ErrNotInChannel) {
		t.Errorf("Verify with a wrong token = %v, want an auth error", err)
	}
}

func TestInstallerStepsFollowTheInstall(t *testing.T) {
	h := newHarness(t)
	s := tui.DefaultSettings()
	s.Channel, s.Secret = channel, goodToken
	steps := installer{e: h.env, host: "web-1"}.Steps(s)
	want := system.InstallSteps()
	if len(steps) != len(want) {
		t.Fatalf("%d steps, want %d", len(steps), len(want))
	}
	for i, st := range steps {
		if st.Name != want[i] {
			t.Errorf("step %d = %q, want %q", i, st.Name, want[i])
		}
		if err := st.Run(t.Context()); err != nil {
			t.Fatalf("%s: %v", st.Name, err)
		}
	}
}

func TestInstallerStepsReportAnEarlyFailure(t *testing.T) {
	h := newHarness(t)
	s := tui.DefaultSettings()
	s.Channel = channel
	if err := (installer{e: h.env, host: "web-1"}).Steps(s)[0].Run(t.Context()); err == nil {
		t.Error("the first step passed with no secret")
	}
}
