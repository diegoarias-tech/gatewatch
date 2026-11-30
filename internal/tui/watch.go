package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type watchItem struct {
	name, about string
	field       func(*Settings) *bool
	noisy       bool
}

var watchItems = [...]watchItem{
	{"Logins", "Every SSH session, and where it came from", func(s *Settings) *bool { return &s.Watch.Logins }, false},
	{"Failures", "Failed logins, to flag a login that follows them", func(s *Settings) *bool { return &s.Watch.Failures }, false},
	{"Privilege", "sudo and su, who became root and what ran", func(s *Settings) *bool { return &s.Watch.Privilege }, false},
	{"Accounts", "Users and groups added, removed or changed", func(s *Settings) *bool { return &s.Watch.Accounts }, false},
	{"Files", "SSH keys, sudoers and other access files", func(s *Settings) *bool { return &s.Watch.Files }, false},
	{"Ports", "New services listening on the network", func(s *Settings) *bool { return &s.Watch.Ports }, false},
	{"Boot", "Server boots and reboots", func(s *Settings) *bool { return &s.Watch.Boot }, false},
	{"Failure digest", "A daily summary of every failed login", func(s *Settings) *bool { return &s.FailureDigest }, true},
	{"Spike alert", "An alert when failed logins pass 30 a minute", func(s *Settings) *bool { return &s.SpikeAlert }, true},
}

type watch struct{ cursor int }

func (w *watch) title() string { return "Watch" }
func (w *watch) keys() []hint {
	return []hint{{"↑↓", "move"}, {"space", "toggle"}, keyContinue, keyBack, keyQuit}
}
func (w *watch) init(*Model) tea.Cmd { return nil }

func (w *watch) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch k.String() {
	case "up", "k":
		w.cursor = (w.cursor + len(watchItems) - 1) % len(watchItems)
	case "down", "j":
		w.cursor = (w.cursor + 1) % len(watchItems)
	case "space", " ", "x":
		f := watchItems[w.cursor].field(&m.settings)
		*f = !*f
	case "enter":
		return next
	case "esc":
		return back
	}
	return nil
}

func (w *watch) view(m *Model) string {
	t := m.theme
	var quiet, noisy [][]string
	on, total := 0, 0
	for i, it := range watchItems {
		mark := t.Muted.Render(glyphOff)
		if *it.field(&m.settings) {
			mark = t.Accent.Render(glyphOn)
			if !it.noisy {
				on++
			}
		}
		cur, name := " ", t.Text.Render(it.name)
		if i == w.cursor {
			cur, name = t.Accent.Render(glyphCursor), t.Accent.Render(it.name)
		}
		row := []string{cur + " " + mark, name, t.Muted.Render(it.about)}
		if it.noisy {
			noisy = append(noisy, row)
			continue
		}
		quiet = append(quiet, row)
		total++
	}
	count := t.Muted.Render(fmt.Sprintf("%d of %d on", on, total))
	rows := columns(append(quiet, noisy...))
	lines := []string{t.Text.Render("What should gatewatch alert on?") + "  " + count, ""}
	lines = append(lines, rows[:len(quiet)]...)
	lines = append(lines, "", t.Warning.Render("Noisy on a public server")+"  "+t.Muted.Render("off by default"))
	return strings.Join(append(lines, rows[len(quiet):]...), "\n")
}
