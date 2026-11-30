package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const tagline = "Know who logs in to your server, and what they do."

var wordmark = []string{
	"┏━╸┏━┓╺┳╸┏━╸╻ ╻┏━┓╺┳╸┏━╸╻ ╻",
	"┃╺┓┣━┫ ┃ ┣╸ ┃╻┃┣━┫ ┃ ┃  ┣━┫",
	"┗━┛╹ ╹ ╹ ┗━╸┗┻┛╹ ╹ ╹ ┗━╸╹ ╹",
}

var letters = map[rune][6]string{
	'g': {".####", "#....", "#..##", "#...#", "#...#", ".###."},
	'a': {".###.", "#...#", "#...#", "#####", "#...#", "#...#"},
	't': {"#####", "..#..", "..#..", "..#..", "..#..", "..#.."},
	'e': {"#####", "#....", "####.", "#....", "#....", "#####"},
	'w': {"#...#", "#...#", "#.#.#", "#.#.#", "##.##", "#...#"},
	'c': {".####", "#....", "#....", "#....", "#....", ".####"},
	'h': {"#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
}

func wordmarkPixels(word string) []string {
	px := make([]string, 6)
	for i, r := range word {
		for y, row := range letters[r] {
			if i > 0 {
				px[y] += "."
			}
			px[y] += row
		}
	}
	return px
}

func bigWordmark(word string) []string {
	px := wordmarkPixels(word)
	out := make([]string, 3)
	for y := range out {
		top, bot := []rune(px[2*y]), []rune(px[2*y+1])
		var b strings.Builder
		for x := range top {
			switch {
			case top[x] == '#' && bot[x] == '#':
				b.WriteRune('█')
			case top[x] == '#':
				b.WriteRune('▀')
			case bot[x] == '#':
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		out[y] = b.String()
	}
	return out
}

const (
	frameStep  = 70 * time.Millisecond
	stillTime  = 3.5
	wideSplash = 100
	tallSplash = 60
)

type revealMsg struct{}

type splash struct{ frame int }

func (s *splash) title() string { return "Welcome" }
func (s *splash) keys() []hint  { return []hint{{"enter", "begin"}, keyQuit} }

func (s *splash) init(m *Model) tea.Cmd {
	if !m.motion {
		return nil
	}
	return frameTick()
}

// taglineFor breaks the tagline after its comma on a screen too narrow for one line.
func taglineFor(width int) string {
	if lipgloss.Width(tagline) <= width {
		return tagline
	}
	if first, rest, ok := strings.Cut(tagline, ", "); ok {
		return first + ",\n" + rest
	}
	return tagline
}

func frameTick() tea.Cmd {
	return tea.Tick(frameStep, func(time.Time) tea.Msg { return revealMsg{} })
}

func (s *splash) update(_ *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case revealMsg:
		s.frame++
		return frameTick()
	case tea.KeyPressMsg:
		if msg.String() == "enter" {
			return next
		}
	}
	return nil
}

func clock(m *Model, frame int, still float64) float64 {
	if !m.motion {
		return still
	}
	return float64(frame) * frameStep.Seconds()
}

func (s *splash) view(m *Model) string {
	t := m.theme
	width := m.content() + 4
	accent := fg(t.Accent)
	from, to := mix(accent, fg(t.Text), 0.55), mix(accent, fg(t.Rule), 0.25)
	now := clock(m, s.frame, stillTime)
	tag := t.Text.Align(lipgloss.Center).Render(taglineFor(width))
	ver := t.Muted.Render(m.deps.Version)
	foot := m.footer(s.keys())

	var block string
	switch {
	case width >= wideSplash:
		art := drawPerimeter(now, 40, 16, false).render(t, m.plain)
		right := strings.Join([]string{gradient(bigWordmark("gatewatch"), from, to, m.plain), "", tag, ver}, "\n")
		top := lipgloss.JoinHorizontal(lipgloss.Center, art, "     ", right)
		block = lipgloss.JoinVertical(lipgloss.Center, top, "", "", foot)
	case width >= tallSplash:
		art := drawPerimeter(now, 30, 11, false).render(t, m.plain)
		block = lipgloss.JoinVertical(lipgloss.Center, art, "", gradient(bigWordmark("gatewatch"), from, to, m.plain),
			"", tag, ver, "", foot)
	default:
		block = lipgloss.JoinVertical(lipgloss.Center, gradient(wordmark, from, to, m.plain), "", tag, ver, "", "", foot)
	}
	return lipgloss.Place(width, 22, lipgloss.Center, lipgloss.Center, block)
}
