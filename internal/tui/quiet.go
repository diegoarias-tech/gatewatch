package tui

import (
	"net/netip"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

const tailnet = "100.64.0.0/10"

type quiet struct {
	input     textinput.Model
	tailscale bool
	invalid   string
}

func newQuiet() *quiet {
	in := textinput.New()
	in.Prompt = glyphCursor + " "
	in.Placeholder = "10.0.0.0/8, 192.168.1.0/24"
	return &quiet{input: in}
}

func (q *quiet) title() string { return "Quiet" }
func (q *quiet) keys() []hint  { return []hint{keyContinue, keyBack, keyQuit} }

func (q *quiet) init(m *Model) tea.Cmd {
	q.tailscale = m.deps.Preflight.HasInterface("tailscale0")
	if len(m.settings.QuietNetworks) > 0 {
		parts := make([]string, 0, len(m.settings.QuietNetworks))
		for _, p := range m.settings.QuietNetworks {
			parts = append(parts, p.String())
		}
		q.input.SetValue(strings.Join(parts, ", "))
	} else if q.tailscale && q.input.Value() == "" {
		q.input.SetValue(tailnet)
	}
	q.input.CursorEnd()
	return q.input.Focus()
}

func (q *quiet) update(m *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc":
			q.input.Blur()
			return back
		case "enter":
			prefixes, err := parsePrefixes(q.input.Value())
			if err != nil {
				q.invalid = "Use networks like 10.0.0.0/8, separated by commas"
				return nil
			}
			m.settings.QuietNetworks = prefixes
			q.input.Blur()
			return next
		}
		q.invalid = ""
	}
	var cmd tea.Cmd
	q.input, cmd = q.input.Update(msg)
	return cmd
}

func parsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := netip.ParsePrefix(f)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

func (q *quiet) view(m *Model) string {
	t := m.theme
	q.input.SetWidth(m.inner() - 4)
	lines := []string{
		t.Text.Render("Logins from these networks raise no alert."),
		t.Muted.Render("Optional. Leave it empty to treat every network the same."),
		"",
	}
	if q.tailscale {
		lines = append(lines, t.Success.Render(glyphOK)+"  "+t.Text.Render("Tailscale found")+t.Muted.Render(", its range is filled in"), "")
	}
	lines = append(lines, q.input.View())
	if q.invalid != "" {
		lines = append(lines, t.Danger.Render(q.invalid))
	}
	return strings.Join(lines, "\n")
}
