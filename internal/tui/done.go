package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const doneStill = 1.3

type done struct{ frame int }

func (d *done) title() string { return "Done" }
func (d *done) keys() []hint  { return []hint{{"enter", "finish"}} }

func (d *done) init(m *Model) tea.Cmd {
	if !m.motion {
		return nil
	}
	return frameTick()
}

func (d *done) update(_ *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case revealMsg:
		d.frame++
		return frameTick()
	case tea.KeyPressMsg:
		if msg.String() == "enter" || msg.String() == "q" {
			return next
		}
	}
	return nil
}

func (d *done) view(m *Model) string {
	t := m.theme
	pw, ph := 20, 9
	if m.inner() >= 84 {
		pw, ph = 24, 10
	}
	art := drawPerimeter(clock(m, d.frame, doneStill), pw, ph, true).render(t, m.plain)
	textWidth := m.inner() - pw - 4
	copyText := "The next SSH login on this server is posted to Slack."
	message := strings.Join([]string{
		t.Success.Render("gatewatch is running"),
		"",
		t.Text.Width(textWidth).Render(copyText),
	}, "\n")
	top := lipgloss.JoinHorizontal(lipgloss.Center, art, "    ", message)
	rows := [][]string{
		{t.Accent.Render("gatewatch status"), t.Muted.Render("Health and recent alerts")},
		{t.Accent.Render("gatewatch doctor"), t.Muted.Render("Checks the journal, Slack and permissions")},
		{t.Accent.Render("gatewatch uninstall"), t.Muted.Render("Removes everything it installed")},
	}
	return strings.Join(append([]string{top, ""}, columns(rows)...), "\n")
}
