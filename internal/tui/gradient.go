package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

func mix(a, b color.Color, t float64) color.Color {
	t = min(max(t, 0), 1)
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	lerp := func(x, y uint32) uint8 {
		return uint8((float64(x>>8)*(1-t) + float64(y>>8)*t) + 0.5)
	}
	return color.RGBA{R: lerp(ar, br), G: lerp(ag, bg), B: lerp(ab, bb), A: 0xff}
}

func fg(s lipgloss.Style) color.Color { return s.GetForeground() }

func gradient(lines []string, from, to color.Color, plain bool) string {
	if plain {
		return strings.Join(lines, "\n")
	}
	cols := 0
	for _, l := range lines {
		cols = max(cols, len([]rune(l)))
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		var b strings.Builder
		for j, r := range []rune(l) {
			if r == ' ' {
				b.WriteRune(r)
				continue
			}
			c := mix(from, to, float64(j)/float64(max(cols-1, 1)))
			b.WriteString(lipgloss.NewStyle().Foreground(c).Render(string(r)))
		}
		out[i] = b.String()
	}
	return strings.Join(out, "\n")
}
