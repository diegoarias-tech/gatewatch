package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/diegoarias-tech/gatewatch/internal/config"
)

type review struct{}

func (r *review) title() string       { return "Review" }
func (r *review) keys() []hint        { return []hint{{"enter", "install"}, keyBack, keyQuit} }
func (r *review) init(*Model) tea.Cmd { return nil }

func (r *review) update(_ *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "enter":
			return next
		case "esc":
			return back
		}
	}
	return nil
}

func (r *review) view(m *Model) string {
	t, s := m.theme, m.settings
	slack := "Incoming webhook"
	if s.Mode == config.ModeBot {
		slack = "Slack app, channel " + s.Channel
	}
	quiet := "none"
	if len(s.QuietNetworks) > 0 {
		parts := make([]string, 0, len(s.QuietNetworks))
		for _, p := range s.QuietNetworks {
			parts = append(parts, p.String())
		}
		quiet = strings.Join(parts, ", ")
	}
	pam := "off"
	if s.Watch.PAM {
		pam = "on"
	}
	rows := [][]string{
		{"Slack", slack},
		{"Watching", watching(s)},
		{"Noisy alerts", noisyAlerts(s)},
		{"Quiet networks", quiet},
		{"PAM hook", pam},
		{"Config", config.DefaultPath},
		{"Secret", config.CredentialDir + "/" + s.SecretName()},
	}
	for _, row := range rows {
		row[0], row[1] = t.Muted.Render(row[0]), t.Text.Render(row[1])
	}
	lines := []string{t.Text.Render("Ready to install.") + " " + t.Muted.Render("Nothing has been written yet."), ""}
	lines = append(lines, columns(rows)...)
	return strings.Join(append(append(lines, ""), alertPreview(t, m.host(), m.inner())...), "\n")
}

// alertPreview draws the message an SSH login posts, without the emoji and flag a terminal cannot be trusted to size.
func alertPreview(t Theme, host string, w int) []string {
	bar := t.Warning.Render(glyphBar) + " "
	body := []string{
		t.Title.Render("SSH login on " + host),
		t.Accent.Render("deploy") + t.Text.Render("  from  ") + t.Accent.Render("203.0.113.24") + t.Text.Render("  with key  ") + t.Accent.Render("q2Xh8m3Rk1vZ"),
		t.Text.Render("Netherlands, DigitalOcean AS14061"),
		t.Text.Render("First login from this network"),
		t.Muted.Render("OPEN  |  ") + t.Warning.Render("High") + t.Muted.Render("  |  09:41  |  "+host+"  |  gatewatch"),
	}
	out := []string{t.Title.Render("gatewatch") + " " + t.Badge.Render("APP") + " " + t.Muted.Render("09:41")}
	for _, l := range body {
		out = append(out, fit(bar+l, w))
	}
	return out
}

func watching(s Settings) string {
	var on, off []string
	for _, it := range watchItems {
		if it.noisy {
			continue
		}
		name := strings.ToLower(it.name)
		if *it.field(&s) {
			on = append(on, name)
		} else {
			off = append(off, name)
		}
	}
	switch {
	case len(off) == 0:
		return "everything"
	case len(on) == 0:
		return "nothing"
	case len(off) <= 2:
		return "everything but " + strings.Join(off, " and ")
	}
	return strings.Join(on, ", ")
}

func noisyAlerts(s Settings) string {
	var on []string
	for _, it := range watchItems {
		if it.noisy && *it.field(&s) {
			on = append(on, strings.ToLower(it.name))
		}
	}
	if len(on) == 0 {
		return "off"
	}
	return strings.Join(on, " and ")
}
