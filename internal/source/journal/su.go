package journal

import (
	"regexp"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

var reSu = regexp.MustCompile(`^(FAILED SU )?\(to (\S+)\) (\S+) on (\S+)$`)

func parseSu(msg string) (event.Event, bool) {
	if m := reSu.FindStringSubmatch(msg); m != nil {
		ev := event.Event{Kind: event.KindPrivilegeGrant, Target: m[2], User: m[3], TTY: m[4], Detail: "su"}
		if m[1] != "" {
			ev.Kind = event.KindPrivilegeFailure
			ev.Detail = "su refused"
		}
		return ev, true
	}
	if strings.HasPrefix(msg, "pam_unix(su:auth): authentication failure;") || strings.HasPrefix(msg, "pam_unix(su-l:auth): authentication failure;") {
		f := pamFields(msg)
		return event.Event{Kind: event.KindPrivilegeFailure, User: f["ruser"], Target: f["user"], TTY: f["tty"], Detail: "su authentication failure"}, true
	}
	return event.Event{}, false
}
