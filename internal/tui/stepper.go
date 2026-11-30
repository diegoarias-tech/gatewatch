package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

type step struct {
	label string
	width int
}

func (m *Model) steps() []screen { return m.screens[1 : len(m.screens)-1] }

func (m *Model) stepper(w int) (line string, lit int) {
	t, at := m.theme, m.at-1
	full := make([]step, 0, len(m.steps()))
	compact := make([]step, 0, len(m.steps()))
	for i, s := range m.steps() {
		var glyph, label string
		switch {
		case i < at:
			glyph, label = t.Muted.Render(glyphOK), t.Muted.Render(s.title())
		case i == at:
			glyph, label = t.Accent.Render(glyphNow), t.Accent.Render(s.title())
		default:
			glyph, label = t.Dim.Render(glyphOff), t.Dim.Render(s.title())
		}
		f := glyph + " " + label
		full = append(full, step{f, lipgloss.Width(f)})
		if i == at {
			compact = append(compact, step{f, lipgloss.Width(f)})
		} else {
			compact = append(compact, step{glyph, lipgloss.Width(glyph)})
		}
	}
	for _, try := range []struct {
		items []step
		sep   int
	}{{full, 3}, {full, 2}, {compact, 1}} {
		if l, n, ok := join(try.items, try.sep, at, w); ok {
			return l, n
		}
	}
	line, lit, _ = join(compact, 1, at, 1<<16)
	return fit(line, w), min(lit, w)
}

func join(items []step, sep, at, w int) (line string, lit int, ok bool) {
	var b strings.Builder
	for i, it := range items {
		if i > 0 {
			b.WriteString(strings.Repeat(" ", sep))
		}
		b.WriteString(it.label)
		if i <= at {
			lit = lipgloss.Width(b.String())
		}
	}
	if at >= len(items) {
		lit = w
	}
	return b.String(), lit, lipgloss.Width(b.String()) <= w
}

func (m *Model) progress(w, lit int) string {
	t := m.theme
	lit = min(lit, w)
	if len(t.Glow) < 2 {
		return t.Accent.Render(strings.Repeat("━", lit)) + t.Rule.Render(strings.Repeat("─", w-lit))
	}
	var b strings.Builder
	for _, c := range lipgloss.Blend1D(max(lit, 2), t.Glow...)[:lit] {
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render("━"))
	}
	return b.String() + t.Rule.Render(strings.Repeat("─", w-lit))
}
