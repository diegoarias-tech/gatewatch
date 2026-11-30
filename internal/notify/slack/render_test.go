package slack

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/rules"
)

var update = flag.Bool("update", false, "rewrite golden files")

var t0 = time.Date(2026, 11, 29, 17, 4, 12, 0, time.UTC)

func testNotifier(t *testing.T) *Notifier {
	t.Helper()
	n, err := New(Options{Token: "xoxb-test", Channel: "C0GATE"})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

var host = event.Host{Name: "web-1", OS: "Debian 13", Version: "0.1.2"}

var nl = event.Geo{CountryCode: "NL", Country: "Netherlands", ASN: 14061, Org: "DigitalOcean"}

func sshLogin(user string) event.Event {
	return event.Event{
		Kind: event.KindLogin, Time: t0, Service: "sshd", User: user,
		Remote: netip.MustParseAddrPort("203.0.113.7:52144"), Method: "publickey",
		Key: event.Key{Type: "ED25519", Fingerprint: "SHA256:q2Xh8m3Rk1vZpL0aE9cT7uYwN4bF6sJdG5"},
	}
}

func goldenIncidents() map[string]event.Incident {
	login := event.Incident{
		Key: "login/web-1/deploy/203.0.113.7", Severity: event.Critical, State: event.StateOpen, Host: host,
		Events: []event.Event{sshLogin("deploy")}, Opened: t0, Updated: t0, Sequence: 1,
		Context: event.Context{Geo: nl, PriorFailures: 41, FirstFromCountry: true, Reasons: []string{
			rules.ReasonPriorFailures(41), rules.ReasonFirstFromCountry,
		}},
	}
	grown := login
	grown.State = event.StateUpdated
	grown.Context.Reasons = slices.Concat(login.Context.Reasons, []string{rules.ReasonKeyInSession})
	grown.Events = []event.Event{
		sshLogin("deploy"),
		{Kind: event.KindPrivilegeGrant, Time: t0.Add(42 * time.Second), User: "deploy", Target: "root", Service: "sudo"},
		{Kind: event.KindPrivilegeGrant, Time: t0.Add(43 * time.Second), User: "deploy", Target: "root", Service: "sudo"},
		{Kind: event.KindPrivilegeGrant, Time: t0.Add(44 * time.Second), User: "deploy", Target: "root", Service: "sudo"},
		{Kind: event.KindFileChange, Time: t0.Add(70 * time.Second), Path: "/root/.ssh/authorized_keys", Change: event.ChangeModified, Detail: "added 1 key"},
		{Kind: event.KindPortOpen, Time: t0.Add(3*time.Minute + 5*time.Second), Port: 4444, Proto: "tcp", Process: "nc"},
	}
	closed := grown
	closed.State = event.StateClosed
	closed.Events = append(slices.Clone(grown.Events), event.Event{Kind: event.KindLogout, Time: t0.Add(6*time.Minute + 12*time.Second), User: "deploy", Service: "sshd"})

	deployLogin := sshLogin("deploy")
	high := event.Incident{
		Key: "login/web-1/deploy/198.51.100.20", Severity: event.High, State: event.StateOpen, Host: host,
		Events: []event.Event{deployLogin}, Opened: t0,
		Context: event.Context{Geo: event.Geo{CountryCode: "FR", Country: "France", ASN: 3215, Org: "Orange"}, FirstFromNetwork: true, Reasons: []string{rules.ReasonFirstFromNetwork}},
	}
	high.Events[0].Remote = netip.MustParseAddrPort("198.51.100.20:40022")

	sudoFail := event.Incident{
		Key: "sudo-failure/web-1/www-data", Severity: event.High, State: event.StateOpen, Host: host, Opened: t0,
		Events:  []event.Event{{Kind: event.KindPrivilegeFailure, Time: t0, User: "www-data", Target: "root", Service: "sudo"}},
		Context: event.Context{Reasons: []string{rules.ReasonPrivilegeRefused("sudo", "www-data")}},
	}
	file := event.Incident{
		Key: "file/web-1/etc/sudoers", Severity: event.High, State: event.StateOpen, Host: host, Opened: t0,
		Events:  []event.Event{{Kind: event.KindFileChange, Time: t0, Path: "/etc/sudoers", Change: event.ChangeModified, Process: "vi"}},
		Context: event.Context{Reasons: []string{rules.ReasonFileChange("/etc/sudoers")}},
	}
	port := event.Incident{
		Key: "port/web-1/tcp/4444", Severity: event.Medium, State: event.StateOpen, Host: host, Opened: t0,
		Events:  []event.Event{{Kind: event.KindPortOpen, Time: t0, Port: 4444, Proto: "tcp", Process: "nc", Service: "nc"}},
		Context: event.Context{Reasons: []string{rules.ReasonPortOpen(4444, "tcp")}},
	}
	started := event.Incident{
		Key: "watcher/web-1", Severity: event.Info, State: event.StateOpen, Host: host, Opened: t0,
		Events: []event.Event{{Kind: event.KindWatcher, Time: t0, Detail: event.WatcherStarted}},
	}
	stopped := started
	stopped.Events = []event.Event{{Kind: event.KindWatcher, Time: t0, Detail: event.WatcherStopped}}
	reloaded := started
	reloaded.Events = []event.Event{{Kind: event.KindWatcher, Time: t0, Detail: event.WatcherConfigChanged}}
	restarted := started
	restarted.State = event.StateUpdated
	restarted.Events = []event.Event{
		{Kind: event.KindWatcher, Time: t0, Detail: event.WatcherStopped},
		{Kind: event.KindWatcher, Time: t0.Add(5 * time.Second), Detail: event.WatcherStarted},
	}
	restartedThrice := restarted
	restartedThrice.Events = slices.Concat(restarted.Events, []event.Event{
		{Kind: event.KindWatcher, Time: t0.Add(40 * time.Second), Detail: event.WatcherStopped},
		{Kind: event.KindWatcher, Time: t0.Add(44 * time.Second), Detail: event.WatcherStarted},
		{Kind: event.KindWatcher, Time: t0.Add(90 * time.Second), Detail: event.WatcherStopped},
		{Kind: event.KindWatcher, Time: t0.Add(97 * time.Second), Detail: event.WatcherStarted},
	})
	stoppedAfterRestarts := restarted
	stoppedAfterRestarts.Events = slices.Concat(restarted.Events, []event.Event{
		{Kind: event.KindWatcher, Time: t0.Add(70 * time.Second), Detail: event.WatcherStopped},
	})
	const pamPackages = "libpam0g 1.5.3-5ubuntu5.7, libpam-modules 1.5.3-5ubuntu5.7, libpam-runtime 1.5.3-5ubuntu5.7"
	pkgUpdate := event.Incident{
		Key: "package_update/1795971852000000000", Severity: event.Medium, State: event.StateOpen, Host: host, Opened: t0,
		Context: event.Context{Updater: "dpkg", Reasons: []string{rules.ReasonPackageUpdate("dpkg")}},
	}
	for i, f := range []string{"common-auth", "common-password", "common-session", "common-session-noninteractive"} {
		pkgUpdate.Events = append(pkgUpdate.Events, event.Event{
			Kind: event.KindFileChange, Time: t0.Add(time.Duration(i) * time.Second), Path: "/etc/pam.d/" + f,
			Change: event.ChangeModified, Updater: "dpkg", Packages: pamPackages,
		})
	}
	pkgUpdateGrown := pkgUpdate
	pkgUpdateGrown.State = event.StateUpdated
	pkgUpdateGrown.Events = append(slices.Clone(pkgUpdate.Events), event.Event{
		Kind: event.KindFileChange, Time: t0.Add(2 * time.Minute), Path: "/etc/ssh/sshd_config", Change: event.ChangeModified,
		Updater: "dpkg", Packages: "openssh-server 1:9.6p1-3ubuntu13.15",
	})

	return map[string]event.Incident{
		"login_critical_open":            login,
		"login_critical_updated":         grown,
		"login_critical_closed":          closed,
		"login_high_open":                high,
		"sudo_failure_high_open":         sudoFail,
		"file_change_high_open":          file,
		"port_open_medium_open":          port,
		"watcher_started":                started,
		"watcher_stopped":                stopped,
		"watcher_config_changed":         reloaded,
		"watcher_restarted":              restarted,
		"watcher_restarted_3":            restartedThrice,
		"watcher_stopped_after_restarts": stoppedAfterRestarts,
		"package_update_medium_open":     pkgUpdate,
		"package_update_medium_updated":  pkgUpdateGrown,
	}
}

func goldenDigest() event.Digest {
	return event.Digest{
		Host: host, From: t0.Add(-24 * time.Hour), To: t0, Total: 1311,
		Failures: []event.FailureGroup{
			{Remote: netip.MustParseAddr("203.0.113.7"), Geo: nl, Attempts: 912, Accounts: []string{"root", "ubuntu"}, Invalid: 37},
			{Remote: netip.MustParseAddr("198.51.100.99"), Geo: event.Geo{CountryCode: "CN", Country: "China", Org: "Chinanet"}, Attempts: 388, Accounts: []string{"root"}, Invalid: 112},
			{Remote: netip.MustParseAddr("192.0.2.14"), Attempts: 11, Invalid: 11},
		},
	}
}

func TestRenderGolden(t *testing.T) {
	n := testNotifier(t)
	cases := map[string]message{}
	for name, inc := range goldenIncidents() {
		cases[name] = n.renderIncident(inc)
	}
	cases["digest"] = n.renderDigest(goldenDigest())
	followUp := goldenIncidents()["login_critical_updated"]
	cases["webhook_followup"] = n.renderFollowUp(followUp)
	cases["webhook_followup_package_update"] = n.renderFollowUp(goldenIncidents()["package_update_medium_updated"])
	cases["test_message"] = n.renderTest()
	cases["test_message_edited"] = n.renderTestEdited()

	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	slices.Sort(names)
	var preview bytes.Buffer
	preview.WriteString("# Slack message previews\n\nOpen each link in Block Kit Builder to see the design.\n\n")
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if err := enc.Encode(cases[name]); err != nil {
				t.Fatal(err)
			}
			got := buf.Bytes()
			path := filepath.Join("testdata", name+".json")
			if *update {
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("missing golden, run with -update: %v", err)
			}
			if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(got)) {
				t.Errorf("%s differs from golden; run go test -update and review the diff", path)
			}
		})
		fmt.Fprintf(&preview, "Preview: %s\n\n- [%s](%s)\n\n", cases[name].preview(), name, builderURL(cases[name]))
	}
	if *update {
		if err := os.WriteFile(filepath.Join("testdata", "preview.md"), preview.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func builderURL(m message) string {
	b, _ := json.Marshal(struct {
		Attachments []attachment `json:"attachments"`
	}{m.Attachments})
	return "https://app.slack.com/block-kit-builder/#" + url.PathEscape(string(b))
}

func TestDigestPreview(t *testing.T) {
	n := testNotifier(t)
	one := []event.Event{{Kind: event.KindBoot, Time: t0, Detail: event.BootClean}}
	tests := []struct {
		name string
		d    event.Digest
		want string
	}{
		{name: "only low-severity events", d: event.Digest{Host: host, Other: append(one, one...)}, want: "Low-severity events on web-1: 2 low-severity events"},
		{name: "failures and other events", d: event.Digest{Host: host, Total: 3, Failures: []event.FailureGroup{{Attempts: 3}}, Other: one}, want: "Failed SSH logins on web-1: 3 attempts from 1 address, 1 other low-severity event"},
		{name: "failures only", d: event.Digest{Host: host, Total: 1, Failures: []event.FailureGroup{{Attempts: 1}}}, want: "Failed SSH logins on web-1: 1 attempt from 1 address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := n.renderDigest(tt.d).preview(); got != tt.want {
				t.Errorf("preview = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPreviewText(t *testing.T) {
	n := testNotifier(t)
	got := n.renderIncident(goldenIncidents()["login_critical_open"]).preview()
	want := "[OPEN] Critical: deploy logged in to web-1 after 41 failed attempts from 203.0.113.7"
	if got != want {
		t.Errorf("preview = %q, want %q", got, want)
	}
}

func TestHostileInput(t *testing.T) {
	hostile := []string{
		"<!channel> pwned",
		"<!here>",
		"<@U012ABCDEF>",
		"<https://evil.example|click me>",
		"https://evil.example/x",
		"evil\x1b[31mred\x07",
		"rtl\u202eevil",
		"tick`break` out",
	}
	n := testNotifier(t)
	for _, s := range hostile {
		t.Run(s, func(t *testing.T) {
			inc := event.Incident{
				Key: s, Severity: event.High, State: event.StateUpdated, Host: event.Host{Name: s, OS: s}, Opened: t0,
				Events: []event.Event{
					{Kind: event.KindLogin, Time: t0, User: s, Method: s, Remote: netip.MustParseAddrPort("192.0.2.1:22")},
					{Kind: event.KindFileChange, Time: t0.Add(time.Second), Path: s, Change: event.ChangeModified, Detail: s, Process: s},
				},
				Context: event.Context{Geo: event.Geo{Country: s, Org: s}, Reasons: []string{s}},
			}
			raw, err := json.Marshal([]message{n.renderIncident(inc), n.renderFollowUp(inc)})
			if err != nil {
				t.Fatal(err)
			}
			var decoded any
			_ = json.Unmarshal(raw, &decoded)
			out := fmt.Sprint(decoded)
			for _, bad := range []string{"<!channel>", "<!here>", "<@U", "<https", "://", "\x1b", "\x07", "\u202e", "`break`"} {
				if strings.Contains(out, bad) {
					t.Errorf("rendered output contains %q", bad)
				}
			}
		})
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		in    string
		limit int
		want  string
	}{
		{"short", 10, "short"},
		{"abcdefghij", 5, "abcd…"},
		{"ab&amp;cd", 5, "ab…"},
		{"ééééé", 3, "éé…"},
	}
	for _, tt := range tests {
		if got := truncate(tt.in, tt.limit); got != tt.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", tt.in, tt.limit, got, tt.want)
		}
	}
}

func TestCountryFlag(t *testing.T) {
	tests := map[string]string{"NL": "🇳🇱", "us": "🇺🇸", "": "", "N": "", "N1": "", "NLD": ""}
	for in, want := range tests {
		if got := countryFlag(in); got != want {
			t.Errorf("countryFlag(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestManifestURL(t *testing.T) {
	u, err := url.Parse(CreateAppURL())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(u.Query().Get("manifest_json")), &m); err != nil {
		t.Fatalf("manifest does not round-trip: %v", err)
	}
	if u.Query().Get("new_app") != "1" {
		t.Error("new_app=1 missing")
	}
}

func TestLocalNetwork(t *testing.T) {
	e := sshLogin("root")
	e.Remote = netip.MustParseAddrPort("100.101.0.7:52144")
	if got := place(event.Geo{Local: true}, e); !strings.Contains(got, "Local network") {
		t.Errorf("place = %q, want a local network", got)
	}
	row := failureRow(event.FailureGroup{Remote: e.Remote.Addr(), Geo: event.Geo{Local: true}, Attempts: 2})
	if !strings.Contains(row, "Local network") {
		t.Errorf("failureRow = %q, want a local network", row)
	}
}

func TestClosedAfter(t *testing.T) {
	tests := []struct {
		name  string
		state event.State
		after time.Duration
		want  string
	}{
		{name: "seconds", state: event.StateClosed, after: 45 * time.Second, want: "Closed after 45s"},
		{name: "minutes", state: event.StateClosed, after: 6*time.Minute + 12*time.Second, want: "Closed after 6m 12s"},
		{name: "hours", state: event.StateClosed, after: 2*time.Hour + 3*time.Second, want: "Closed after 2h 0m 3s"},
		{name: "open says nothing", state: event.StateOpen, after: time.Minute, want: ""},
		{name: "updated says nothing", state: event.StateUpdated, after: time.Minute, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inc := event.Incident{State: tt.state, Severity: event.Critical, Events: []event.Event{sshLogin("deploy"), {Kind: event.KindLogout, Time: t0.Add(tt.after), User: "deploy"}}}
			if got := closedAfter(inc); got != tt.want {
				t.Fatalf("closedAfter = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestKeyStep(t *testing.T) {
	tests := []struct {
		detail string
		want   string
	}{
		{"added 1 key", "added 1 key to /home/x/.ssh/authorized_keys"},
		{"removed 2 keys", "removed 2 keys from /home/x/.ssh/authorized_keys"},
		{"added 1 key, removed 1 key", "added 1 key, removed 1 key in /home/x/.ssh/authorized_keys"},
		{"modified", "modified /home/x/.ssh/authorized_keys"},
	}
	for _, tt := range tests {
		e := event.Event{Kind: event.KindFileChange, Path: "/home/x/.ssh/authorized_keys", Change: event.ChangeModified, Detail: tt.detail}
		if got := step(e); got != tt.want {
			t.Errorf("step(%q) = %q, want %q", tt.detail, got, tt.want)
		}
	}
}

func TestTimelineCollapsesRepeats(t *testing.T) {
	sudo := event.Event{Kind: event.KindPrivilegeGrant, User: "gwtester", Target: "root", Service: "sudo"}
	at := func(e event.Event, d time.Duration) event.Event {
		e.Time = t0.Add(d)
		return e
	}
	passwd := event.Event{Kind: event.KindFileChange, Path: "/etc/passwd", Change: event.ChangeModified}
	tests := []struct {
		name   string
		events []event.Event
		want   string
	}{
		{
			name:   "consecutive repeats become one line with the first offset",
			events: []event.Event{at(sudo, 3*time.Second), at(sudo, 4*time.Second), at(sudo, 5*time.Second), at(sudo, 6*time.Second), at(sudo, 7*time.Second)},
			want:   "`+0:03`  gwtester became root with sudo, 5 times",
		},
		{
			name:   "a single step has no count",
			events: []event.Event{at(sudo, 3*time.Second)},
			want:   "`+0:03`  gwtester became root with sudo",
		},
		{
			name:   "repeats split by another step stay apart",
			events: []event.Event{at(sudo, 3*time.Second), at(passwd, 4*time.Second), at(sudo, 5*time.Second)},
			want:   "`+0:03`  gwtester became root with sudo\n`+0:04`  modified /etc/passwd\n`+0:05`  gwtester became root with sudo",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inc := event.Incident{Events: append([]event.Event{sshLogin("gwtester")}, tt.events...)}
			if got := strings.Join(timeline(inc), "\n"); got != tt.want {
				t.Fatalf("timeline =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestTimelineLimitCountsLines(t *testing.T) {
	inc := event.Incident{Events: []event.Event{sshLogin("deploy")}}
	for i := range maxTimeline + 3 {
		port := event.Event{Kind: event.KindPortOpen, Time: t0.Add(time.Duration(i) * time.Second), Port: uint16(1000 + i), Proto: "tcp", Process: "nc"}
		inc.Events = append(inc.Events, port, port)
	}
	lines := timeline(inc)
	if len(lines) != maxTimeline+1 || lines[maxTimeline] != "_and 3 more_" {
		t.Fatalf("got %d lines ending %q, want %d ending \"_and 3 more_\"", len(lines), lines[len(lines)-1], maxTimeline+1)
	}
}

// TestOneEmojiLeadsTheHeading checks each message has one emoji, first in its heading, and at most one flag.
func TestOneEmojiLeadsTheHeading(t *testing.T) {
	shortcode := regexp.MustCompile(`:[a-z][a-z0-9_+-]*:`)
	date := regexp.MustCompile(`<!date\^[^>]*>`)
	n := testNotifier(t)
	msgs := map[string]message{"digest": n.renderDigest(goldenDigest()), "test": n.renderTest(), "test edited": n.renderTestEdited()}
	for name, inc := range goldenIncidents() {
		msgs[name] = n.renderIncident(inc)
		msgs[name+" follow-up"] = n.renderFollowUp(inc)
	}
	for name, m := range msgs {
		var texts []string
		for _, b := range m.Attachments[0].Blocks {
			if b.Text != nil {
				texts = append(texts, b.Text.Text)
			}
			for _, el := range b.Elements {
				if tx, ok := el.(text); ok {
					texts = append(texts, tx.Text)
				}
			}
		}
		all := strings.Join(texts, "\n")
		found := shortcode.FindAllStringIndex(date.ReplaceAllString(all, "date"), -1)
		if len(found) != 1 || found[0][0] != 0 {
			t.Errorf("%s: %d emoji, want one leading the heading: %q", name, len(found), all)
		}
		flags := 0
		for _, r := range all {
			if r >= 0x1F1E6 && r <= 0x1F1FF {
				flags++
			}
		}
		if flags > 2 {
			t.Errorf("%s: %d flags, want at most one", name, flags/2)
		}
	}
}
