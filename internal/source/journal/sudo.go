package journal

import (
	"path"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

const pamSudoAuthFailed = "pam_unix(sudo:auth): authentication failure;"

func parseSudo(msg string) (event.Event, bool) {
	if strings.HasPrefix(msg, pamSudoAuthFailed) {
		f := pamFields(msg)
		return event.Event{Kind: event.KindPrivilegeFailure, User: f["ruser"], Target: f["user"], TTY: f["tty"], Detail: "authentication failure"}, true
	}
	user, rest, ok := strings.Cut(msg, " : ")
	if !ok || strings.ContainsAny(user, " \t") {
		return event.Event{}, false
	}
	head, command, ok := strings.Cut(rest, "COMMAND=")
	if !ok {
		return event.Event{}, false
	}
	ev := event.Event{User: user, Target: "root", Detail: program(command)}
	var reasons []string
	for part := range strings.SplitSeq(head, ";") {
		part = strings.TrimSpace(part)
		k, v, kv := strings.Cut(part, "=")
		switch {
		case part == "":
		case kv && k == "TTY":
			ev.TTY = v
		case kv && k == "USER":
			ev.Target = v
		case kv:
		default:
			reasons = append(reasons, part)
		}
	}
	ev.Kind = event.KindPrivilegeGrant
	if len(reasons) > 0 {
		ev.Kind = event.KindPrivilegeFailure
		ev.Detail = failureDetail(reasons[0]) + ": " + ev.Detail
	}
	return ev, true
}

// program keeps only the base name of the command, never its arguments.
func program(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	return path.Base(fields[0])
}

func failureDetail(reason string) string {
	switch {
	case strings.Contains(reason, "incorrect password attempt"):
		return "incorrect password"
	case strings.Contains(reason, "NOT in sudoers"):
		return "not in sudoers"
	case strings.Contains(reason, "command not allowed"):
		return "command not allowed"
	case strings.Contains(reason, "password is required"):
		return "password required"
	default:
		return "refused"
	}
}
