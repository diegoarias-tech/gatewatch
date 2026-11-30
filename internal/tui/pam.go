package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

type pam struct{}

func (p *pam) title() string       { return "PAM" }
func (p *pam) keys() []hint        { return []hint{{"←→", "choose"}, keyContinue, keyBack, keyQuit} }
func (p *pam) init(*Model) tea.Cmd { return nil }

func (p *pam) update(m *Model, msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch k.String() {
	case "left", "right", "h", "l", "tab", "space", " ":
		m.settings.Watch.PAM = !m.settings.Watch.PAM
	case "y":
		m.settings.Watch.PAM = true
	case "n":
		m.settings.Watch.PAM = false
	case "enter":
		return next
	case "esc":
		return back
	}
	return nil
}

func (p *pam) view(m *Model) string {
	t := m.theme
	opt := func(label string, on bool) string {
		if on {
			return t.Accent.Render(glyphOn + " " + label)
		}
		return t.Muted.Render(glyphOff + " " + label)
	}
	return strings.Join([]string{
		t.Text.Render("Alert the moment an SSH session opens."),
		t.Muted.Render("Adds one line to /etc/pam.d/sshd. Off by default."),
		"",
		opt("No PAM hook", !m.settings.Watch.PAM) + "    " + opt("Add PAM hook", m.settings.Watch.PAM),
	}, "\n")
}
