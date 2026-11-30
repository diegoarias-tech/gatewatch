package journal

import (
	"regexp"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// accountRule maps one shadow-utils message to an account change; user, group and suffix index the submatches, 0 for none.
type accountRule struct {
	re     *regexp.Regexp
	user   int
	group  int
	suffix int
	detail string
}

var accountRules = []accountRule{
	{regexp.MustCompile(`^new user: name=([^,]+),`), 1, 0, 0, "account created"},
	{regexp.MustCompile(`^delete user '([^']+)'$`), 1, 0, 0, "account removed"},
	{regexp.MustCompile(`^add '([^']+)' to group '([^']+)'$`), 1, 2, 2, "added to group"},
	{regexp.MustCompile(`^delete '([^']+)' from group '([^']+)'$`), 1, 2, 2, "removed from group"},
	{regexp.MustCompile(`^user (\S+) added by \S+ to group (\S+)$`), 1, 2, 2, "added to group"},
	{regexp.MustCompile(`^user (\S+) removed by \S+ from group (\S+)$`), 1, 2, 2, "removed from group"},
	{regexp.MustCompile(`^change user '([^']+)' shell from`), 1, 0, 0, "shell changed"},
	{regexp.MustCompile(`^change user '([^']+)' home from`), 1, 0, 0, "home changed"},
	{regexp.MustCompile(`^change user name '([^']+)' to '([^']+)'$`), 1, 0, 2, "account renamed to"},
	{regexp.MustCompile(`^change user '([^']+)' UID from`), 1, 0, 0, "uid changed"},
	{regexp.MustCompile(`^lock user '([^']+)' password$`), 1, 0, 0, "password locked"},
	{regexp.MustCompile(`^unlock user '([^']+)' password$`), 1, 0, 0, "password unlocked"},
	{regexp.MustCompile(`^new group: name=([^,]+),`), 0, 1, 0, "group created"},
	{regexp.MustCompile(`^group '([^']+)' removed$`), 0, 1, 0, "group removed"},
	{regexp.MustCompile(`^group changed in /etc/group \(group ([^/]+)/`), 0, 1, 0, "group changed"},
	{regexp.MustCompile(`^pam_unix\((?:passwd|chpasswd):chauthtok\): password changed for (\S+)$`), 1, 0, 0, "password changed"},
	{regexp.MustCompile(`^changed password expiry for (\S+)$`), 1, 0, 0, "password policy changed"},
}

func parseAccount(msg string) (event.Event, bool) {
	for _, r := range accountRules {
		m := r.re.FindStringSubmatch(msg)
		if m == nil {
			continue
		}
		ev := event.Event{Kind: event.KindAccountChange, Detail: r.detail}
		if r.user > 0 {
			ev.User = m[r.user]
		}
		if r.group > 0 {
			ev.Target = m[r.group]
		}
		if r.suffix > 0 {
			ev.Detail += " " + m[r.suffix]
		}
		return ev, true
	}
	return event.Event{}, false
}
