package tui

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
)

func instantDeps() Deps {
	return Deps{Version: "v0.1.2", Host: "web-1", Preflight: demoPreflight{}, Slack: demoSlack{}, Installer: demoInstaller{}}
}

type harness struct {
	t     *testing.T
	m     *Model
	width int
}

func newHarness(t *testing.T) *harness { return newHarnessAt(t, 80) }

func newHarnessAt(t *testing.T, width int) *harness {
	t.Helper()
	m := New(t.Context(), instantDeps(), Options{Plain: true, ReducedMotion: true})
	h := &harness{t: t, m: m, width: width}
	h.send(tea.WindowSizeMsg{Width: width, Height: 24})
	h.run(m.Init())
	return h
}

func (h *harness) send(msg tea.Msg) {
	_, cmd := h.m.Update(msg)
	h.run(cmd)
}

func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	select {
	case msg := <-got:
		switch msg := msg.(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				h.run(c)
			}
		case spinMsg, revealMsg, nil:
		default:
			h.send(msg)
		}
	case <-time.After(50 * time.Millisecond):
	}
}

func (h *harness) key(keys ...string) {
	for _, k := range keys {
		h.send(keyMsg(k))
	}
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	r, _ := utf8.DecodeRuneInString(k)
	return tea.KeyPressMsg{Code: r, Text: k}
}

func (h *harness) snapshot(name string) {
	h.t.Helper()
	out := ansi.Strip(h.m.View().Content)
	lines := strings.Split(out, "\n")
	if len(lines) > 24 {
		h.t.Errorf("%s: %d lines, want at most 24", name, len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > h.width {
			h.t.Errorf("%s: line %d is %d wide, want at most %d", name, i, w, h.width)
		}
	}
	h.t.Run(name, func(t *testing.T) { golden.RequireEqual(t, out) })
}

func TestScreens(t *testing.T) { walkScreens(t, newHarness(t)) }

func TestScreensWide(t *testing.T) { walkScreens(t, newHarnessAt(t, 100)) }

func TestScreensNarrow(t *testing.T) { walkScreens(t, newHarnessAt(t, 60)) }

func walkScreens(t *testing.T, h *harness) {
	t.Helper()
	h.snapshot("splash")
	h.key("enter")
	h.snapshot("preflight")
	h.key("enter")
	h.snapshot("slack-mode")
	h.key("enter")
	h.snapshot("slack-token")
	h.typeText("nope")
	h.key("enter")
	h.snapshot("slack-token-invalid")
	h.key("esc", "down", "enter")
	h.snapshot("slack-webhook")
	h.key("esc", "k", "enter")
	h.typeText("xoxb-1-2-3")
	h.key("enter")
	h.snapshot("slack-channel")
	h.typeText("C0123456789")
	h.key("enter")
	h.snapshot("slack-verified")
	h.key("enter")
	h.snapshot("watch")
	h.key("down", "down", "space", "enter")
	h.snapshot("quiet")
	h.key("enter")
	h.snapshot("pam")
	h.key("y", "enter")
	h.snapshot("review")
	h.key("enter")
	h.snapshot("install")
	h.key("enter")
	h.snapshot("done")

	s := h.m.Settings()
	if s.Mode != config.ModeBot || s.Channel != "C0123456789" || s.Secret != "xoxb-1-2-3" {
		t.Errorf("slack settings = %v %q %q", s.Mode, s.Channel, s.Secret)
	}
	if s.Watch.Privilege || !s.Watch.Logins {
		t.Errorf("watch = %+v, want privilege off and the rest on", s.Watch)
	}
	if len(s.QuietNetworks) != 1 || s.QuietNetworks[0].String() != tailnet {
		t.Errorf("quiet networks = %v, want %s", s.QuietNetworks, tailnet)
	}
	if !s.Watch.PAM {
		t.Error("PAM hook off, want on")
	}
}

type notInChannel struct{ demoSlack }

func (notInChannel) Verify(context.Context, Settings) (Workspace, error) {
	return Workspace{}, notify.ErrNotInChannel
}

func TestSlackNotInChannel(t *testing.T) {
	h := newHarness(t)
	h.m.deps.Slack = notInChannel{}
	h.key("enter", "enter", "enter")
	h.typeText("xoxb-1")
	h.key("enter")
	h.typeText("C0123456789")
	h.key("enter")
	h.snapshot("slack-not-in-channel")
	h.key("enter")
	if h.m.at != 2 {
		t.Fatalf("at step %d after a failed verify, want to stay on Slack", h.m.at)
	}
}

func TestEscGoesBack(t *testing.T) {
	h := newHarness(t)
	h.key("enter", "enter", "esc")
	if h.m.at != 1 {
		t.Fatalf("at step %d after esc on Slack, want preflight", h.m.at)
	}
}

func TestSettingsConfig(t *testing.T) {
	s := DefaultSettings()
	s.Channel = "C0123456789"
	p, _ := parsePrefixes("100.64.0.1/10")
	s.QuietNetworks = p
	c := s.Config("web-1")
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if c.Alerts.QuietNetworks[0].String() != tailnet || c.Host.Name != "web-1" {
		t.Errorf("config = %+v", c)
	}
}

func TestProgramFlow(t *testing.T) {
	m := New(t.Context(), instantDeps(), Options{Plain: true, ReducedMotion: true})
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	contains := func(s string) func([]byte) bool {
		return func(b []byte) bool { return strings.Contains(ansi.Strip(string(b)), s) }
	}
	teatest.WaitFor(t, tm.Output(), contains(tagline), teatest.WithDuration(3*time.Second))
	tm.Send(keyMsg("enter"))
	teatest.WaitFor(t, tm.Output(), contains("1 warning"), teatest.WithDuration(3*time.Second))
	tm.Send(keyMsg("ctrl+c"))
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
	if !m.aborted || m.finished {
		t.Errorf("aborted=%v finished=%v, want a clean abort", m.aborted, m.finished)
	}
}

func TestWorkspaceString(t *testing.T) {
	if got := (Workspace{Team: "Acme", Channel: "ops-alerts"}).String(); got != "Connected to Acme, #ops-alerts" {
		t.Errorf("with a team = %q", got)
	}
	if got := (Workspace{Channel: "ops-alerts"}).String(); got != "Connected to #ops-alerts" {
		t.Errorf("without a team = %q", got)
	}
}
