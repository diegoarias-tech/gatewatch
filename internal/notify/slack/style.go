package slack

import "github.com/diegoarias-tech/gatewatch/internal/event"

// Attachment bar colors, from the dark theme's status colors.
const (
	colorDestructive = "#ef4444"
	colorWarning     = "#f59e0b"
	colorInfo        = "#3b82f6"
	colorSuccess     = "#22c55e"
	colorMuted       = "#a7aeb1"
)

func severityColor(inc event.Incident) string {
	if inc.State == event.StateClosed {
		return colorSuccess
	}
	switch inc.Severity {
	case event.Critical:
		return colorDestructive
	case event.High:
		return colorWarning
	case event.Medium:
		return colorInfo
	default:
		return colorMuted
	}
}

func severityWord(s event.Severity) string {
	switch s {
	case event.Critical:
		return "Critical"
	case event.High:
		return "High"
	case event.Medium:
		return "Medium"
	default:
		return "Info"
	}
}

func stateWord(s event.State) string {
	switch s {
	case event.StateUpdated:
		return "UPDATED"
	case event.StateClosed:
		return "CLOSED"
	default:
		return "OPEN"
	}
}

func countryFlag(cc string) string {
	if len(cc) != 2 {
		return ""
	}
	var out []rune
	for _, c := range []byte(cc) {
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c < 'A' || c > 'Z' {
			return ""
		}
		out = append(out, rune(0x1F1E6+int(c-'A')))
	}
	return string(out)
}
