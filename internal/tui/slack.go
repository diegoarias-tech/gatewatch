package tui

import (
	"errors"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
)

type slackPhase int

const (
	phaseMode slackPhase = iota
	phaseToken
	phaseChannel
	phaseWebhook
	phaseCheck
)

type (
	verifiedMsg struct {
		ws  Workspace
		err error
	}
	testedMsg struct{ err error }
)

type slack struct {
	phase     slackPhase
	choice    int
	input     textinput.Model
	invalid   string
	qr        string
	spin      spinner
	verifying bool
	testing   bool
	ws        *Workspace
	err       error
	tested    bool
}

func newSlack() *slack {
	in := textinput.New()
	in.Prompt = glyphCursor + " "
	return &slack{input: in, qr: qrCode(createAppURL)}
}

func (s *slack) title() string { return "Slack" }

func (s *slack) keys() []hint {
	switch {
	case s.phase == phaseMode:
		return []hint{{"↑↓", "choose"}, {"enter", "select"}, keyBack, keyQuit}
	case s.phase == phaseCheck && s.busy():
		return []hint{keyQuit}
	case s.phase == phaseCheck && s.err != nil:
		return []hint{{"enter", "try again"}, {"esc", "edit"}, keyQuit}
	default:
		return []hint{keyContinue, keyBack, keyQuit}
	}
}

func (s *slack) init(*Model) tea.Cmd { return nil }

func (s *slack) busy() bool { return s.verifying || s.testing }

func (s *slack) ask(placeholder, value string, secret bool) tea.Cmd {
	s.input.Placeholder = placeholder
	s.input.SetValue(value)
	s.input.EchoMode = textinput.EchoNormal
	if secret {
		s.input.EchoMode = textinput.EchoPassword
		s.input.EchoCharacter = '•'
	}
	s.invalid = ""
	return s.input.Focus()
}

func (s *slack) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case spinMsg:
		return s.spin.step(msg, s.busy())
	case verifiedMsg:
		s.verifying = false
		if msg.err != nil {
			s.err = msg.err
			return nil
		}
		s.ws = &msg.ws
		return s.sendTest(m)
	case testedMsg:
		s.testing = false
		s.err = msg.err
		s.tested = msg.err == nil
		return nil
	case tea.KeyPressMsg:
		return s.key(m, msg)
	}
	if s.input.Focused() {
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return cmd
	}
	return nil
}

func (s *slack) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch s.phase {
	case phaseMode:
		switch msg.String() {
		case "up", "k":
			s.choice = 0
		case "down", "j":
			s.choice = 1
		case "esc":
			return back
		case "enter":
			if s.choice == 0 {
				m.settings.Mode = config.ModeBot
				s.phase = phaseToken
				return s.ask("xoxb-", m.settings.Secret, true)
			}
			m.settings.Mode = config.ModeWebhook
			s.phase = phaseWebhook
			return s.ask("https://hooks.slack.com/services/...", m.settings.Secret, true)
		}
		return nil
	case phaseCheck:
		if s.busy() {
			return nil
		}
		switch msg.String() {
		case "esc":
			s.reset()
			if m.settings.Mode == config.ModeWebhook {
				s.phase = phaseWebhook
				return s.ask("https://hooks.slack.com/services/...", m.settings.Secret, true)
			}
			s.phase = phaseChannel
			return s.ask("C0123456789", m.settings.Channel, false)
		case "enter":
			if s.tested {
				return next
			}
			return s.check(m)
		}
		return nil
	}
	switch msg.String() {
	case "esc":
		s.input.Blur()
		if s.phase == phaseChannel {
			s.phase = phaseToken
			return s.ask("xoxb-", m.settings.Secret, true)
		}
		s.phase = phaseMode
		return nil
	case "enter":
		return s.submit(m)
	}
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	s.invalid = ""
	return cmd
}

func (s *slack) submit(m *Model) tea.Cmd {
	v := strings.TrimSpace(s.input.Value())
	switch s.phase {
	case phaseToken:
		if !strings.HasPrefix(v, "xoxb-") {
			s.invalid = "A bot token starts with xoxb-"
			return nil
		}
		m.settings.Secret = v
		s.phase = phaseChannel
		return s.ask("C0123456789", m.settings.Channel, false)
	case phaseChannel:
		if !config.ValidChannelID(v) {
			s.invalid = "A channel ID starts with C or G, like C0123456789"
			return nil
		}
		m.settings.Channel = v
	case phaseWebhook:
		if !strings.HasPrefix(v, "https://hooks.slack.com/") {
			s.invalid = "A webhook URL starts with https://hooks.slack.com/"
			return nil
		}
		m.settings.Secret = v
	}
	s.input.Blur()
	s.phase = phaseCheck
	return s.check(m)
}

func (s *slack) reset() {
	s.ws, s.err, s.tested, s.verifying, s.testing = nil, nil, false, false, false
}

func (s *slack) check(m *Model) tea.Cmd {
	s.reset()
	if m.settings.Mode == config.ModeWebhook {
		return s.sendTest(m)
	}
	s.verifying = true
	ctx, cfg, v := m.ctx, m.settings, m.deps.Slack
	return tea.Batch(s.spin.start(), func() tea.Msg {
		ws, err := v.Verify(ctx, cfg)
		return verifiedMsg{ws: ws, err: err}
	})
}

func (s *slack) sendTest(m *Model) tea.Cmd {
	s.testing = true
	ctx, cfg, v := m.ctx, m.settings, m.deps.Slack
	return tea.Batch(s.spin.start(), func() tea.Msg { return testedMsg{err: v.SendTest(ctx, cfg)} })
}

func (s *slack) view(m *Model) string {
	t := m.theme
	s.input.SetWidth(m.inner() - 4)
	switch s.phase {
	case phaseMode:
		return s.modeView(t)
	case phaseToken:
		return s.tokenView(m)
	case phaseChannel:
		return strings.Join([]string{
			t.Text.Render("Which channel should alerts go to?"),
			t.Muted.Render("Open the channel, click its name, copy the ID at the bottom."),
			"",
			s.input.View(),
			s.invalidView(t),
		}, "\n")
	case phaseWebhook:
		return strings.Join([]string{
			t.Text.Render("Paste the incoming webhook URL."),
			t.Muted.Render("App settings, Incoming Webhooks, Add New Webhook."),
			"",
			s.input.View(),
			s.invalidView(t),
		}, "\n")
	}
	return s.checkView(m)
}

func (s *slack) tokenView(m *Model) string {
	t := m.theme
	room := m.inner() - lipgloss.Width(s.qr) - 3
	link := t.Accent.Render(hyperlink(createAppURL, "api.slack.com/apps"))
	steps := [][]string{
		{t.Accent.Render("1"), t.Text.Render("Create the app from the manifest")},
		{"", link + t.Muted.Render(" or scan")},
		{t.Accent.Render("2"), t.Text.Render("Install it to your workspace")},
		{t.Accent.Render("3"), t.Text.Render("Paste the Bot User OAuth Token")},
	}
	withQR := room >= lipgloss.Width(strings.Join(columns(steps), "\n"))
	if !withQR {
		room, steps[1][1] = m.inner(), link
	}
	s.input.SetWidth(room - 4)
	left := append([]string{t.Text.Render("Connect a Slack app."), ""}, columns(steps)...)
	left = append(left, "", s.input.View(), s.invalidView(t))
	col := lipgloss.NewStyle().Width(room).Render(fitLines(strings.Join(left, "\n"), room))
	if !withQR {
		return col
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, col, "   ", s.qr)
}

func (s *slack) modeView(t Theme) string {
	opts := [...][2]string{
		{"Slack app", "Recommended, updates alerts in place"},
		{"Incoming webhook", "One URL, cannot edit alerts"},
	}
	rows := make([][]string, len(opts))
	for i, o := range opts {
		mark, name := " ", t.Text.Render(o[0])
		if i == s.choice {
			mark, name = t.Accent.Render(glyphCursor), t.Accent.Render(o[0])
		}
		rows[i] = []string{mark, name, t.Muted.Render(o[1])}
	}
	return strings.Join(append([]string{t.Text.Render("How should gatewatch reach Slack?"), ""}, columns(rows)...), "\n")
}

func (s *slack) invalidView(t Theme) string {
	if s.invalid == "" {
		return ""
	}
	return t.Danger.Render(s.invalid)
}

func (s *slack) checkView(m *Model) string {
	t := m.theme
	lines := []string{t.Success.Render("Slack is connected"), ""}
	switch {
	case s.busy():
		lines[0] = t.Muted.Render("Checking Slack")
	case s.err != nil:
		lines[0] = t.Danger.Render("Slack is not connected yet")
	}
	if m.settings.Mode == config.ModeBot {
		switch {
		case s.verifying:
			lines = append(lines, s.spin.view(t)+"  "+t.Muted.Render("Checking the token and channel"))
		case s.ws != nil:
			lines = append(lines, t.Success.Render(glyphOK)+"  "+t.Text.Render(s.ws.String()))
		case s.err != nil:
			lines = append(lines, t.Danger.Render(glyphFail)+"  "+t.Text.Render(slackFailure(s.err)), "   "+t.Muted.Render(slackFix(s.err)))
		}
	}
	switch {
	case s.testing:
		lines = append(lines, s.spin.view(t)+"  "+t.Muted.Render("Sending a test alert"))
	case s.tested:
		lines = append(lines, t.Success.Render(glyphOK)+"  "+t.Text.Render("Test alert sent")+t.Muted.Render(", check Slack"))
	case s.err != nil && (m.settings.Mode == config.ModeWebhook || s.ws != nil):
		lines = append(lines, t.Danger.Render(glyphFail)+"  "+t.Text.Render("The test alert did not go through"), "   "+t.Muted.Render(s.err.Error()))
	}
	return strings.Join(lines, "\n")
}

func slackFailure(err error) string {
	if errors.Is(err, notify.ErrNotInChannel) {
		return "The app is not in that channel yet"
	}
	return "Slack did not accept these settings"
}

func slackFix(err error) string {
	if errors.Is(err, notify.ErrNotInChannel) {
		return "Type /invite @gatewatch in the channel, then press enter"
	}
	return err.Error()
}
