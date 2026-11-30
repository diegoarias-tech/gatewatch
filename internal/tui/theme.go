package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme holds the styles of every screen.
type Theme struct {
	Title   lipgloss.Style
	Text    lipgloss.Style
	Muted   lipgloss.Style
	Accent  lipgloss.Style
	Success lipgloss.Style
	Warning lipgloss.Style
	Danger  lipgloss.Style
	Dim     lipgloss.Style
	Rule    lipgloss.Style
	Card    lipgloss.Style
	Key     lipgloss.Style
	Badge   lipgloss.Style
	Glow    []color.Color
}

// NewTheme builds the theme for a dark or light background; plain drops every color for NO_COLOR.
func NewTheme(dark, plain bool) Theme {
	if plain {
		base := lipgloss.NewStyle()
		return Theme{
			Title: base.Bold(true), Text: base, Muted: base, Accent: base.Bold(true),
			Success: base, Warning: base, Danger: base.Bold(true), Dim: base, Rule: base, Key: base.Bold(true), Badge: base,
			Card: base.Border(lipgloss.RoundedBorder()).Padding(0, 2),
		}
	}
	pick := lipgloss.LightDark(dark)
	c := func(light, darkHex string) color.Color { return pick(lipgloss.Color(light), lipgloss.Color(darkHex)) }
	fg := c("#141718", "#fefefe")
	muted := c("#5a6164", "#a7aeb1")
	accent := c("#0a5fb8", "#58a6ff")
	border := c("#c9d0d4", "#343839")
	violet := c("#7a3fd6", "#a77bf3")
	edgeBlue := c("#8db8ea", "#2f5f9e")
	edgeViolet := c("#c3a6f2", "#5a3f96")
	return Theme{
		Title:   lipgloss.NewStyle().Foreground(fg).Bold(true),
		Text:    lipgloss.NewStyle().Foreground(fg),
		Muted:   lipgloss.NewStyle().Foreground(muted),
		Accent:  lipgloss.NewStyle().Foreground(accent).Bold(true),
		Success: lipgloss.NewStyle().Foreground(c("#178741", "#22c55e")),
		Warning: lipgloss.NewStyle().Foreground(c("#a46907", "#f59e0b")),
		Danger:  lipgloss.NewStyle().Foreground(c("#ea1414", "#ef4444")),
		Dim:     lipgloss.NewStyle().Foreground(c("#9aa2a6", "#5f676a")),
		Rule:    lipgloss.NewStyle().Foreground(border),
		Card: lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 2).
			BorderForegroundBlend(edgeBlue, border, border, edgeViolet, border, edgeBlue),
		Key:   lipgloss.NewStyle().Foreground(accent),
		Badge: lipgloss.NewStyle().Foreground(muted).Background(c("#e4e8ea", "#232729")).Padding(0, 1),
		Glow:  []color.Color{accent, violet},
	}
}
