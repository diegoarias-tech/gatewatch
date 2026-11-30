package journal

import (
	"regexp"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

const detailInvalidUser = "invalid user"

var (
	reAccepted        = regexp.MustCompile(`^Accepted (publickey|password|keyboard-interactive/pam) for (\S+) from (\S+) port (\d+) ssh2(?:: (\S+) (SHA256:\S+))?$`)
	reFailed          = regexp.MustCompile(`^Failed (password|publickey|keyboard-interactive/pam|none) for (invalid user )?(.*) from (\S+) port (\d+) ssh2`)
	reInvalid         = regexp.MustCompile(`^Invalid user .* from (\S+) port (\d+)$`)
	reClosedInvalid   = regexp.MustCompile(`^Connection (?:closed|reset) by invalid user .* (\S+) port (\d+) \[preauth\]$`)
	reClosedAuthUser  = regexp.MustCompile(`^Connection (?:closed|reset) by authenticating user (\S+) (\S+) port (\d+) \[preauth\]$`)
	reMaxAttempts     = regexp.MustCompile(`^(?:error: )?maximum authentication attempts exceeded for (invalid user )?(.*) from (\S+) port (\d+) ssh2 \[preauth\]$`)
	reDisconnected    = regexp.MustCompile(`^Disconnected from user (\S+) (\S+) port (\d+)$`)
	reSessionClosed   = regexp.MustCompile(`^pam_unix\(sshd:session\): session closed for user (\S+)$`)
	pamSSHDAuthFailed = "pam_unix(sshd:auth): authentication failure;"
)

func parseSSHD(msg string) (event.Event, bool) {
	if m := reAccepted.FindStringSubmatch(msg); m != nil {
		return event.Event{
			Kind:   event.KindLogin,
			User:   m[2],
			Remote: remote(m[3], m[4]),
			Method: m[1],
			Key:    event.Key{Type: m[5], Fingerprint: m[6]},
		}, true
	}
	if m := reFailed.FindStringSubmatch(msg); m != nil {
		return failure(m[2] != "", m[3], m[4], m[5], m[1], "failed "+m[1]), true
	}
	if m := reMaxAttempts.FindStringSubmatch(msg); m != nil {
		return failure(m[1] != "", m[2], m[3], m[4], "", "maximum attempts exceeded"), true
	}
	if m := reInvalid.FindStringSubmatch(msg); m != nil {
		return failure(true, "", m[1], m[2], "", ""), true
	}
	if m := reClosedInvalid.FindStringSubmatch(msg); m != nil {
		return failure(true, "", m[1], m[2], "", ""), true
	}
	if m := reClosedAuthUser.FindStringSubmatch(msg); m != nil {
		return failure(false, m[1], m[2], m[3], "", "closed before authenticating"), true
	}
	if m := reDisconnected.FindStringSubmatch(msg); m != nil {
		return event.Event{Kind: event.KindLogout, User: m[1], Remote: remote(m[2], m[3])}, true
	}
	if m := reSessionClosed.FindStringSubmatch(msg); m != nil {
		return event.Event{Kind: event.KindLogout, User: m[1]}, true
	}
	if strings.HasPrefix(msg, pamSSHDAuthFailed) {
		f := pamFields(msg)
		return failure(false, f["user"], f["rhost"], "", "password", "pam authentication failure"), true
	}
	return event.Event{}, false
}

// failure never carries the name an invalid user tried, so a typo of a real password never reaches Slack.
func failure(invalid bool, user, host, port, method, detail string) event.Event {
	ev := event.Event{Kind: event.KindLoginFailure, Remote: remote(host, port), Method: method, User: user, Detail: detail}
	if invalid {
		ev.User = ""
		ev.UnknownUser = true
		ev.Detail = detailInvalidUser
	}
	return ev
}
