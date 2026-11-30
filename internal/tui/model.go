// Package tui is the interactive setup, from Slack credentials to a running service.
package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	maxWidth = 96
	minWidth = 44
	gutter   = 2
)

type screen interface {
	init(m *Model) tea.Cmd
	update(m *Model, msg tea.Msg) tea.Cmd
	view(m *Model) string
	title() string
	keys() []hint
}

type hint struct{ key, action string }

type (
	nextMsg struct{}
	backMsg struct{}
)

func next() tea.Msg { return nextMsg{} }
func back() tea.Msg { return backMsg{} }

// Model is the whole setup flow.
type Model struct {
	ctx      context.Context
	deps     Deps
	theme    Theme
	plain    bool
	motion   bool
	width    int
	settings Settings
	screens  []screen
	at       int
	aborted  bool
	finished bool
}

// Options tune how the setup renders.
type Options struct {
	Plain         bool
	ReducedMotion bool
}

// New builds the setup flow over deps.
func New(ctx context.Context, deps Deps, opts Options) *Model {
	m := &Model{
		ctx: ctx, deps: deps, plain: opts.Plain, motion: !opts.ReducedMotion,
		theme: NewTheme(true, opts.Plain), width: 80, settings: DefaultSettings(),
	}
	m.screens = []screen{
		&splash{}, &preflight{}, newSlack(), &watch{}, newQuiet(), &pam{}, &review{}, &install{}, &done{},
	}
	return m
}

// Settings returns what the setup collected.
func (m *Model) Settings() Settings { return m.settings }

// Init starts the first screen.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, m.screens[0].init(m))
}

// Update routes a message to the current screen.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.theme = NewTheme(msg.IsDark(), m.plain)
		return m, nil
	case tea.WindowSizeMsg:
		m.width = msg.Width
		return m, nil
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			m.aborted = true
			return m, tea.Quit
		}
	case nextMsg:
		if m.at == len(m.screens)-1 {
			m.finished = true
			return m, tea.Quit
		}
		m.at++
		return m, m.screens[m.at].init(m)
	case backMsg:
		if m.at > 1 {
			m.at--
		}
		return m, nil
	}
	return m, m.screens[m.at].update(m, msg)
}

// View draws the current screen inside the panel, with the footer under it.
func (m *Model) View() tea.View {
	s := m.screens[m.at]
	if m.at == 0 {
		return tea.NewView(s.view(m))
	}
	inner := m.inner()
	body := lipgloss.NewStyle().Width(inner).Render(fitLines(m.header()+"\n\n"+s.view(m), inner))
	page := m.theme.Card.Render(body) + "\n" + strings.Repeat(" ", 3) + fit(m.footer(s.keys()), inner)
	return tea.NewView(lipgloss.NewStyle().Padding(1, 2).Render(page))
}

func (m *Model) host() string {
	if m.deps.Host != "" {
		return m.deps.Host
	}
	return "this server"
}

func (m *Model) content() int { return max(min(m.width-4, maxWidth), minWidth) }

func (m *Model) inner() int { return m.content() - 6 }

func (m *Model) header() string {
	line, lit := m.stepper(m.inner())
	return line + "\n" + m.progress(m.inner(), lit)
}

func (m *Model) footer(keys []hint) string {
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, m.theme.Key.Render(k.key)+" "+m.theme.Muted.Render(k.action))
	}
	return strings.Join(parts, "   ")
}

func fit(s string, w int) string { return ansi.Truncate(s, max(w, 1), "…") }

func fitLines(s string, w int) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = fit(l, w)
	}
	return strings.Join(lines, "\n")
}

func columns(rows [][]string) []string {
	var widths []int
	for _, r := range rows {
		for i, c := range r {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], lipgloss.Width(c))
		}
	}
	out := make([]string, len(rows))
	for j, r := range rows {
		var b strings.Builder
		for i, c := range r {
			b.WriteString(c)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-lipgloss.Width(c)+gutter))
			}
		}
		out[j] = b.String()
	}
	return out
}

var (
	keyQuit     = hint{"ctrl+c", "quit"}
	keyBack     = hint{"esc", "back"}
	keyContinue = hint{"enter", "continue"}
)
