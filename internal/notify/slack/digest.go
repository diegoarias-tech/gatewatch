package slack

import (
	"fmt"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

const maxDigestRows = 10

func (n *Notifier) renderDigest(d event.Digest) message {
	title := "Failed SSH logins"
	if len(d.Failures) == 0 {
		title = "Low-severity events"
	}
	summary := digestSummary(d)
	blocks := []block{
		section(fmt.Sprintf(":bar_chart:  *%s on %s*", title, plain(d.Host.Name))),
	}
	for i, g := range d.Failures {
		if i == maxDigestRows {
			rest := len(d.Failures) - maxDigestRows
			blocks = append(blocks, contextLine(fmt.Sprintf("%d more %s", rest, plural(rest, "address", "addresses"))))
			break
		}
		blocks = append(blocks, section(failureRow(g)))
	}
	blocks = append(blocks, contextLine(strings.Join([]string{summary, slackDate(d.From) + " to " + slackDate(d.To), plain(d.Host.Name), "gatewatch " + clean(versionOf(d.Host))}, sep)))
	return card(colorMuted, fmt.Sprintf("%s on %s: %s", title, literal(d.Host.Name), summary), blocks...)
}

// digestSummary counts what the digest holds, naming failed logins only when there are some.
func digestSummary(d event.Digest) string {
	var parts []string
	if len(d.Failures) > 0 {
		parts = append(parts, fmt.Sprintf("%d %s from %d %s", d.Total, plural(d.Total, "attempt", "attempts"), len(d.Failures), plural(len(d.Failures), "address", "addresses")))
	}
	if n := len(d.Other); n > 0 {
		kind := "low-severity"
		if len(d.Failures) > 0 {
			kind = "other low-severity"
		}
		parts = append(parts, fmt.Sprintf("%d %s %s", n, kind, plural(n, "event", "events")))
	}
	return strings.Join(parts, ", ")
}

// failureRow renders one address: chip, count, location and usernames tried, with no country flag.
func failureRow(g event.FailureGroup) string {
	var where []string
	switch {
	case g.Geo.Country != "":
		where = append(where, clean(g.Geo.Country))
	case g.Geo.Local:
		where = append(where, "Local network")
	}
	if g.Geo.Org != "" {
		where = append(where, clean(g.Geo.Org))
	}
	line := fmt.Sprintf("%s  %d %s", code(g.Remote.String()), g.Attempts, plural(g.Attempts, "attempt", "attempts"))
	if len(where) > 0 {
		line += "  " + strings.Join(where, ", ")
	}
	var who []string
	for _, a := range g.Accounts {
		who = append(who, code(a))
	}
	if g.Invalid > 0 {
		who = append(who, fmt.Sprintf("%d %s that %s not exist", g.Invalid, plural(g.Invalid, "account", "accounts"), plural(g.Invalid, "does", "do")))
	}
	if len(who) > 0 {
		line += "\n" + joinList(who)
	}
	return line
}

// joinList writes a, b and c.
func joinList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

func (n *Notifier) renderTest() message {
	return card(colorInfo, "[TEST] gatewatch can post to this channel",
		section(":satellite_antenna:  *gatewatch test message*"),
		contextLine("*TEST*"+sep+"posted by gatewatch test, edited once to prove edits work"))
}

func (n *Notifier) renderTestEdited() message {
	return card(colorSuccess, "[TEST] gatewatch can post and edit in this channel",
		section(":white_check_mark:  *gatewatch test message*"),
		contextLine("*PASSED*"+sep+"posting and editing both work"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
