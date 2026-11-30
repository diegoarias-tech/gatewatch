package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const revealStep = 180 * time.Millisecond

type checkDoneMsg struct {
	run    int
	index  int
	result Result
}

type preflight struct {
	checks  []Check
	results []*Result
	run     int
	spin    spinner
}

func (p *preflight) title() string { return "Preflight" }

func (p *preflight) keys() []hint {
	again := hint{"r", "run again"}
	switch {
	case p.running():
		return []hint{keyQuit}
	case p.blocked():
		return []hint{again, keyBack, keyQuit}
	}
	return []hint{keyContinue, again, keyQuit}
}

func (p *preflight) init(m *Model) tea.Cmd {
	p.checks = m.deps.Preflight.Checks()
	p.results = make([]*Result, len(p.checks))
	p.run++
	if !m.motion {
		return p.runCheck(m, 0)
	}
	return tea.Batch(p.spin.start(), p.runCheck(m, 0))
}

func (p *preflight) runCheck(m *Model, i int) tea.Cmd {
	if i >= len(p.checks) {
		return nil
	}
	run, c, motion := p.run, p.checks[i], m.motion
	return func() tea.Msg {
		start := time.Now()
		r := c.Run(m.ctx)
		if motion {
			_ = wait(m.ctx, revealStep-time.Since(start))
		}
		return checkDoneMsg{run: run, index: i, result: r}
	}
}

func (p *preflight) running() bool {
	for _, r := range p.results {
		if r == nil {
			return true
		}
	}
	return false
}

func (p *preflight) blocked() bool {
	for _, r := range p.results {
		if r != nil && !r.OK && !r.Warn {
			return true
		}
	}
	return false
}

func (p *preflight) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case spinMsg:
		return p.spin.step(msg, p.running())
	case checkDoneMsg:
		if msg.run != p.run {
			return nil
		}
		p.results[msg.index] = &msg.result
		return p.runCheck(m, msg.index+1)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "enter":
			if !p.running() && !p.blocked() {
				return next
			}
		case "r":
			if !p.running() {
				return p.init(m)
			}
		case "esc":
			return back
		}
	}
	return nil
}

func (p *preflight) view(m *Model) string {
	t := m.theme
	rows := make([][]string, len(p.checks))
	current := -1
	for i, c := range p.checks {
		switch r := p.results[i]; {
		case r == nil && current < 0:
			current = i
			glyph := t.Muted.Render(glyphOff)
			if m.motion {
				glyph = p.spin.view(t)
			}
			rows[i] = []string{glyph, t.Text.Render(c.Name), t.Muted.Render("checking")}
		case r == nil:
			rows[i] = []string{t.Dim.Render(glyphOff), t.Dim.Render(c.Name), ""}
		case r.OK:
			rows[i] = []string{t.Success.Render(glyphOK), t.Text.Render(c.Name), t.Muted.Render(r.Detail)}
		case r.Warn:
			rows[i] = []string{t.Warning.Render(glyphWarn), t.Text.Render(c.Name), t.Warning.Render(r.Detail)}
		default:
			rows[i] = []string{t.Danger.Render(glyphFail), t.Text.Render(c.Name), t.Danger.Render(r.Detail)}
		}
	}
	lines := make([]string, 0, len(rows)+3)
	for i, row := range columns(rows) {
		if m.motion && current >= 0 && i > current {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, row)
		if r := p.results[i]; r != nil && !r.OK && r.Fix != "" {
			lines = append(lines, strings.Repeat(" ", 1+gutter)+t.Muted.Render(r.Fix))
		}
	}
	return strings.Join(append(lines, "", p.summary(t)), "\n")
}

func (p *preflight) summary(t Theme) string {
	done, warns, fails := 0, 0, 0
	for _, r := range p.results {
		switch {
		case r == nil:
		case r.OK:
			done++
		case r.Warn:
			done++
			warns++
		default:
			done++
			fails++
		}
	}
	switch {
	case done < len(p.results):
		return ""
	case fails > 0:
		return t.Danger.Render(plural(fails, "problem") + " to fix before setup can go on")
	case warns > 0:
		return t.Warning.Render(plural(warns, "warning")) + t.Muted.Render(", setup can go on")
	}
	return t.Success.Render("All checks passed")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
