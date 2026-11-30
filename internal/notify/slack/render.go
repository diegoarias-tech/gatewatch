package slack

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

const (
	maxTimeline = 25
	maxPackages = 20
	// sep joins the fields of a muted line.
	sep = "  |  "
)

// renderIncident renders an incident as one card: heading, user and source, reasons, session, footer.
func (n *Notifier) renderIncident(inc event.Incident) message {
	lead := leadEvent(inc)
	if lead.Kind == event.KindWatcher {
		return n.renderLifecycle(inc)
	}
	blocks := []block{section(strings.Join(append([]string{heading(inc)}, subjectLines(inc)...), "\n"))}
	if w := whyLine(inc); w != "" {
		blocks = append(blocks, section(w))
	}
	if inc.Context.Updater != "" {
		blocks = append(blocks, updateBlocks(inc)...)
	} else if t := timeline(inc); len(t) > 0 {
		blocks = append(blocks, section(strings.Join(t, "\n")))
	}
	blocks = append(blocks, contextLine(footer(inc)))
	return card(severityColor(inc), preview(inc, lead), blocks...)
}

// renderFollowUp is what a webhook posts when an incident grows: its heading, the newest step and the footer.
func (n *Notifier) renderFollowUp(inc event.Incident) message {
	lead := leadEvent(inc)
	if lead.Kind == event.KindWatcher {
		return n.renderLifecycle(inc)
	}
	if len(inc.Events) < 2 {
		return n.renderIncident(inc)
	}
	last := inc.Events[len(inc.Events)-1]
	line := code(offset(last.Time.Sub(lead.Time))) + "  " + step(last)
	if inc.Context.Updater != "" {
		line = code(last.Path) + "  " + clean(string(last.Change))
	}
	fallback := fmt.Sprintf("[%s] %s: %s on %s", stateWord(inc.State), severityWord(inc.Severity), literal(stepText(last)), literal(inc.Host.Name))
	return card(severityColor(inc), fallback, section(heading(inc)+"\n"+line), contextLine(footer(inc)))
}

// heading is the bold title, led by the message's only emoji.
func heading(inc event.Incident) string {
	return emoji(inc) + "  *" + title(inc) + "*"
}

func emoji(inc event.Incident) string {
	if inc.Context.Updater != "" {
		return ":package:"
	}
	switch e := leadEvent(inc); e.Kind {
	case event.KindLogin:
		return ":closed_lock_with_key:"
	case event.KindPrivilegeGrant:
		return ":crown:"
	case event.KindPrivilegeFailure:
		return ":no_entry:"
	case event.KindAccountChange:
		return ":bust_in_silhouette:"
	case event.KindFileChange:
		if authorizedKeysPath(e.Path) {
			return ":key:"
		}
		return ":memo:"
	case event.KindPortOpen:
		return ":electric_plug:"
	case event.KindBoot:
		return ":zap:"
	}
	return ":rotating_light:"
}

func authorizedKeysPath(p string) bool {
	base := path.Base(p)
	return base == "authorized_keys" || base == "authorized_keys2"
}

func title(inc event.Incident) string {
	host := plain(inc.Host.Name)
	if inc.Context.Updater != "" {
		return "Package update on " + host
	}
	switch e := leadEvent(inc); e.Kind {
	case event.KindLogin:
		return "SSH login on " + host
	case event.KindLoginFailure:
		return "Failed SSH login on " + host
	case event.KindPrivilegeGrant:
		return "Privilege grant on " + host
	case event.KindPrivilegeFailure:
		return "Failed privilege escalation on " + host
	case event.KindAccountChange:
		return "Account change on " + host
	case event.KindFileChange:
		return "Watched file changed on " + host
	case event.KindPortOpen:
		return "New listening port on " + host
	case event.KindBoot:
		return "Host boot on " + host
	}
	if len(inc.Events) == 0 && len(inc.Context.Reasons) > 0 {
		return "Failed login spike on " + host
	}
	return "Event on " + host
}

// subjectLines are the user, action and target as chips, plus a location line for a remote address.
func subjectLines(inc event.Incident) []string {
	if inc.Context.Updater != "" {
		return nil
	}
	e := leadEvent(inc)
	switch e.Kind {
	case event.KindLogin, event.KindLoginFailure:
		line := code(e.User) + "  from  " + code(remoteAddr(e))
		switch {
		case e.Key.Type != "":
			line += "  with key  " + code(shortFingerprint(e.Key.Fingerprint))
		case e.Method != "":
			line += "  with  " + clean(e.Method)
		}
		if p := place(inc.Context.Geo, e); p != "" {
			return []string{line, p}
		}
		return []string{line}
	case event.KindPrivilegeGrant:
		return []string{code(e.User) + "  became  " + code(target(e)) + "  with  " + code(e.Service)}
	case event.KindPrivilegeFailure:
		return []string{code(e.User) + "  tried to become  " + code(target(e)) + "  with  " + code(e.Service)}
	case event.KindAccountChange:
		line := code(accountSubject(e))
		if e.Detail != "" {
			line += "  " + clean(e.Detail)
		}
		if e.Service != "" {
			line += "  with  " + code(e.Service)
		}
		return []string{line}
	case event.KindFileChange:
		what := clean(string(e.Change))
		if e.Detail != "" {
			what = clean(e.Detail)
		}
		line := code(e.Path) + "  " + what
		if e.Process != "" {
			line += "  by  " + code(e.Process)
		}
		return []string{line}
	case event.KindPortOpen:
		line := code(fmt.Sprintf("%d/%s", e.Port, e.Proto)) + "  opened"
		if e.Process != "" {
			line += "  by  " + code(e.Process)
		}
		return []string{line}
	}
	return nil
}

func remoteAddr(e event.Event) string {
	if !e.Remote.IsValid() {
		return "local"
	}
	return e.Remote.Addr().String()
}

// place is the flag, country and network of a remote address, or that it is local.
func place(g event.Geo, e event.Event) string {
	if !e.Remote.IsValid() {
		return ""
	}
	var parts []string
	switch {
	case g.Country != "":
		parts = append(parts, strings.TrimSpace(countryFlag(g.CountryCode)+"  "+clean(g.Country)))
	case g.Local:
		parts = append(parts, "Local network")
	}
	if g.Org != "" {
		org := clean(g.Org)
		if g.ASN != 0 {
			org += fmt.Sprintf(" AS%d", g.ASN)
		}
		parts = append(parts, org)
	}
	return strings.Join(parts, ", ")
}

// whyLine is the reasons as one line, starting on a capital, leaving out any the heading already says.
func whyLine(inc event.Incident) string {
	var rs []string
	for _, r := range inc.Context.Reasons {
		if r = clean(r); r != "" && !restates(inc, r) {
			rs = append(rs, r)
		}
	}
	if len(rs) == 0 {
		return ""
	}
	s := strings.Join(rs, ", ")
	return strings.ToUpper(s[:1]) + s[1:]
}

// restates reports whether reason r only repeats the heading or subject line, using the rules' exact wording.
func restates(inc event.Incident, r string) bool {
	if inc.Context.Updater != "" {
		return true
	}
	if len(inc.Events) != 1 {
		return false
	}
	e := inc.Events[0]
	switch e.Kind {
	case event.KindFileChange:
		return r == clean("a change to "+e.Path)
	case event.KindPortOpen:
		return strings.HasPrefix(r, "a new listening port ")
	case event.KindPrivilegeFailure:
		return strings.HasSuffix(r, clean(" refused for "+e.User))
	case event.KindAccountChange:
		return r == "an account or group changed"
	}
	return false
}

// footer is the state, severity, time, host and incident key in one muted context line.
func footer(inc event.Incident) string {
	parts := []string{"*" + stateWord(inc.State) + "*", severityWord(inc.Severity), slackDate(leadEvent(inc).Time)}
	if c := closedAfter(inc); c != "" {
		parts = append(parts, strings.ToLower(c[:1])+c[1:])
	}
	parts = append(parts, plain(inc.Host.Name), "gatewatch "+clean(versionOf(inc.Host)))
	return strings.Join(parts, sep)
}

func versionOf(h event.Host) string {
	if h.Version == "" {
		return "dev"
	}
	return h.Version
}

// updateBlocks name the package manager and the files it changed, grouped by folder, then what it installed.
func updateBlocks(inc event.Incident) []block {
	files := updatedPaths(inc.Events)
	line := fmt.Sprintf("%s  changed %d watched %s", code(inc.Context.Updater), len(files), plural(len(files), "file", "files"))
	var names []string
	if dir := commonDir(files); dir != "" {
		line += "  in  " + code(dir)
		for _, f := range files {
			names = append(names, clean(path.Base(f)))
		}
	} else {
		for _, f := range files {
			names = append(names, plain(f))
		}
	}
	if len(names) > maxTimeline {
		names = append(names[:maxTimeline], fmt.Sprintf("and %d more", len(names)-maxTimeline))
	}
	out := []block{section(line + "\n" + strings.Join(names, ", "))}
	if pkgs := updatePackages(inc.Events); len(pkgs) > 0 {
		out = append(out, contextLine(clean(joinList(pkgs))))
	}
	return out
}

// updatedPaths lists each changed path once, in the order first changed.
func updatedPaths(evs []event.Event) []string {
	var out []string
	for _, e := range evs {
		if !slices.Contains(out, e.Path) {
			out = append(out, e.Path)
		}
	}
	return out
}

func commonDir(paths []string) string {
	if len(paths) < 2 {
		return ""
	}
	dir := path.Dir(paths[0])
	for _, p := range paths[1:] {
		if path.Dir(p) != dir {
			return ""
		}
	}
	return dir
}

// updatePackages merges what each change saw installed, keeping the order and counting what its source left out.
func updatePackages(evs []event.Event) []string {
	var out []string
	more := false
	for _, e := range evs {
		for p := range strings.SplitSeq(e.Packages, ", ") {
			switch {
			case p == "":
			case strings.HasPrefix(p, "and "):
				more = true
			case !slices.Contains(out, p):
				out = append(out, p)
			}
		}
	}
	if len(out) > maxPackages {
		out = append(out[:maxPackages], fmt.Sprintf("%d more", len(out)-maxPackages))
	} else if more {
		out = append(out, "more")
	}
	return out
}

// renderLifecycle renders a watcher start, stop or run of restarts as one muted line.
func (n *Notifier) renderLifecycle(inc event.Incident) message {
	what, note := lifecycleSummary(inc)
	parts := []string{fmt.Sprintf("%s  *gatewatch %s* on %s", lifecycleEmoji(inc, what), what, plain(inc.Host.Name))}
	if note != "" {
		parts = append(parts, note)
	}
	parts = append(parts, slackDate(lastEvent(inc).Time))
	if inc.Host.OS != "" {
		parts = append(parts, clean(inc.Host.OS))
	}
	parts = append(parts, "version "+clean(versionOf(inc.Host)))
	return card(colorMuted, preview(inc, leadEvent(inc)), contextLine(strings.Join(parts, sep)))
}

func lifecycleEmoji(inc event.Incident, what string) string {
	switch {
	case strings.HasPrefix(what, "restarted"):
		return ":arrows_counterclockwise:"
	case lastEvent(inc).Detail == event.WatcherStopped:
		return ":octagonal_sign:"
	case lastEvent(inc).Detail == event.WatcherConfigChanged:
		return ":gear:"
	}
	return ":white_check_mark:"
}

func lifecycle(detail string) string {
	switch detail {
	case event.WatcherStarted:
		return "started"
	case event.WatcherStopped:
		return "stopped"
	case event.WatcherConfigChanged:
		return "reloaded its configuration"
	default:
		return clean(detail)
	}
}

// lifecycleSummary says what the watcher did last, counting the restarts a folded run of stops and starts holds.
func lifecycleSummary(inc event.Incident) (what, note string) {
	last := lastEvent(inc)
	restarts, down := 0, time.Duration(0)
	for i := 1; i < len(inc.Events); i++ {
		if inc.Events[i].Detail == event.WatcherStarted && inc.Events[i-1].Detail == event.WatcherStopped {
			restarts++
			down = inc.Events[i].Time.Sub(inc.Events[i-1].Time)
		}
	}
	switch {
	case restarts == 0:
		return lifecycle(last.Detail), ""
	case last.Detail == event.WatcherStarted && restarts == 1:
		return "restarted", "down " + downtime(down)
	case last.Detail == event.WatcherStarted:
		return fmt.Sprintf("restarted %d times", restarts), "last down " + downtime(down)
	case restarts == 1:
		return lifecycle(last.Detail), "after a restart"
	default:
		return lifecycle(last.Detail), fmt.Sprintf("after %d restarts", restarts)
	}
}

func downtime(d time.Duration) string {
	if d < time.Second {
		return "less than a second"
	}
	return duration(d)
}

func leadEvent(inc event.Incident) event.Event {
	if len(inc.Events) == 0 {
		return event.Event{Time: inc.Opened}
	}
	return inc.Events[0]
}

func lastEvent(inc event.Incident) event.Event {
	if len(inc.Events) == 0 {
		return event.Event{Time: inc.Opened}
	}
	return inc.Events[len(inc.Events)-1]
}

// preview is the lock screen's line: state, severity, then one plain sentence.
func preview(inc event.Incident, e event.Event) string {
	host := literal(inc.Host.Name)
	var s string
	switch e.Kind {
	case event.KindLogin:
		s = fmt.Sprintf("%s logged in to %s", literal(e.User), host)
		if n := inc.Context.PriorFailures; n > 0 && e.Remote.IsValid() {
			s += fmt.Sprintf(" after %d failed %s from %s", n, plural(n, "attempt", "attempts"), e.Remote.Addr())
		} else if e.Remote.IsValid() {
			s += " from " + e.Remote.Addr().String()
		}
	case event.KindLoginFailure:
		s = fmt.Sprintf("failed SSH login as %s on %s", literal(e.User), host)
		if e.Remote.IsValid() {
			s += " from " + e.Remote.Addr().String()
		}
	case event.KindPrivilegeGrant:
		s = fmt.Sprintf("%s became %s on %s", literal(e.User), literal(target(e)), host)
	case event.KindPrivilegeFailure:
		s = fmt.Sprintf("%s failed to become %s on %s", literal(e.User), literal(target(e)), host)
	case event.KindAccountChange:
		s = fmt.Sprintf("account %s changed on %s", literal(accountSubject(e)), host)
	case event.KindFileChange:
		s = fmt.Sprintf("%s %s on %s", literal(e.Path), literal(string(e.Change)), host)
	case event.KindPortOpen:
		s = fmt.Sprintf("port %d/%s opened on %s", e.Port, literal(e.Proto), host)
	case event.KindBoot:
		s = host + " booted"
	case event.KindWatcher:
		what, note := lifecycleSummary(inc)
		if strings.HasPrefix(note, "after ") {
			return fmt.Sprintf("gatewatch %s on %s %s", what, host, note)
		}
		return fmt.Sprintf("gatewatch %s on %s", what, host)
	default:
		s = "failed login spike on " + host
	}
	if inc.Context.Updater != "" {
		files := len(updatedPaths(inc.Events))
		s = fmt.Sprintf("package update changed %d watched %s on %s", files, plural(files, "file", "files"), host)
	}
	if c := closedAfter(inc); c != "" {
		s += ", " + strings.ToLower(c[:1]) + c[1:]
	}
	return fmt.Sprintf("[%s] %s: %s", stateWord(inc.State), severityWord(inc.Severity), s)
}

// closedAfter is how long a closed incident's session lasted, from its first event to its last.
func closedAfter(inc event.Incident) string {
	if inc.State != event.StateClosed || len(inc.Events) == 0 {
		return ""
	}
	return "Closed after " + duration(inc.Events[len(inc.Events)-1].Time.Sub(inc.Events[0].Time))
}

func duration(d time.Duration) string {
	d = max(d, 0).Round(time.Second)
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func target(e event.Event) string {
	if e.Target != "" {
		return e.Target
	}
	return e.User
}

// accountSubject is who an account change is about: the account, or the group when no account is named.
func accountSubject(e event.Event) string {
	if e.User != "" {
		return e.User
	}
	return e.Target
}

func shortFingerprint(fp string) string {
	fp = strings.TrimPrefix(fp, "SHA256:")
	if len(fp) > 12 {
		fp = fp[:12]
	}
	return fp
}

func slackDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return fmt.Sprintf("<!date^%d^{date_short_pretty} at {time_secs}|%s>", t.Unix(), t.UTC().Format("2006-01-02 15:04:05 UTC"))
}

// timeline is one line per step after the first, its offset in a chip, repeated steps shown once with a count.
func timeline(inc event.Incident) []string {
	if len(inc.Events) < 2 {
		return nil
	}
	start := inc.Events[0].Time
	evs := inc.Events[1:]
	var out []string
	for i := 0; i < len(evs); {
		if len(out) == maxTimeline {
			rest := 0
			for j := i; j < len(evs); {
				k := 1
				for j+k < len(evs) && stepText(evs[j+k]) == stepText(evs[j]) {
					k++
				}
				rest++
				j += k
			}
			out = append(out, fmt.Sprintf("_and %d more_", rest))
			break
		}
		s, n := stepText(evs[i]), 1
		for i+n < len(evs) && stepText(evs[i+n]) == s {
			n++
		}
		line := code(offset(evs[i].Time.Sub(start))) + "  " + step(evs[i])
		if n > 1 {
			line += fmt.Sprintf(", %d times", n)
		}
		out = append(out, line)
		i += n
	}
	return out
}

func offset(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Round(time.Second)
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("+%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("+%d:%02d", m, s)
}

// step is one session step as a mrkdwn line, host text made inert.
func step(e event.Event) string {
	switch e.Kind {
	case event.KindPrivilegeGrant:
		return fmt.Sprintf("%s became %s with %s", plain(e.User), plain(target(e)), plain(e.Service))
	case event.KindPrivilegeFailure:
		return fmt.Sprintf("failed to become %s with %s", plain(target(e)), plain(e.Service))
	case event.KindFileChange:
		if e.Detail != "" {
			return fmt.Sprintf("%s%s %s", clean(e.Detail), keysPreposition(e.Detail), plain(e.Path))
		}
		return fmt.Sprintf("%s %s", clean(string(e.Change)), plain(e.Path))
	case event.KindAccountChange:
		return fmt.Sprintf("changed account %s: %s", plain(accountSubject(e)), clean(e.Detail))
	case event.KindPortOpen:
		return fmt.Sprintf("opened port %d/%s for %s", e.Port, plain(e.Proto), plain(e.Process))
	case event.KindLogin:
		return fmt.Sprintf("another login as %s", plain(e.User))
	case event.KindLogout:
		return fmt.Sprintf("%s logged out", plain(e.User))
	default:
		if e.Detail != "" {
			return clean(e.Detail)
		}
		return strings.ReplaceAll(string(e.Kind), "_", " ")
	}
}

// stepText is a step as plain text, for comparing repeats and for a preview.
func stepText(e event.Event) string {
	return strings.ReplaceAll(step(e), "`", "")
}

// keysPreposition joins a key count detail such as "added 1 key" to the file it names.
func keysPreposition(detail string) string {
	added, removed := strings.HasPrefix(detail, "added "), strings.Contains(detail, "removed ")
	switch {
	case added && removed:
		return " in"
	case added:
		return " to"
	case removed:
		return " from"
	}
	return ""
}
