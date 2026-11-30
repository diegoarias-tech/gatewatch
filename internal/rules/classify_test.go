package rules

import (
	"slices"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

func TestRootOnlyChangesOutsideASession(t *testing.T) {
	file := func(p string, c event.Change, detail string) event.Event {
		return event.Event{Kind: event.KindFileChange, Time: t0, User: "root", Path: p, Change: c, Detail: detail}
	}
	extraFile := func(p string) event.Event {
		return event.Event{Kind: event.KindFileChange, Time: t0, Path: p, Change: event.ChangeModified, Service: event.ExtraPath}
	}
	tests := []struct {
		name   string
		ev     event.Event
		want   event.Severity
		reason string
	}{
		{name: "a key added for root", ev: file("/root/.ssh/authorized_keys", event.ChangeModified, "added 1 key"), want: event.Critical, reason: ReasonKeyAdded("/root/.ssh/authorized_keys")},
		{name: "a key added for another account", ev: file("/home/alice/.ssh/authorized_keys", event.ChangeModified, "added 1 key, removed 1 key"), want: event.Critical, reason: ReasonKeyAdded("/home/alice/.ssh/authorized_keys")},
		{name: "a new authorized_keys2 file", ev: file("/home/alice/.ssh/authorized_keys2", event.ChangeCreated, "added 2 keys"), want: event.Critical, reason: ReasonKeyAdded("/home/alice/.ssh/authorized_keys2")},
		{name: "a key removed", ev: file("/home/alice/.ssh/authorized_keys", event.ChangeModified, "removed 1 key"), want: event.High, reason: ReasonFileChange("/home/alice/.ssh/authorized_keys")},
		{name: "authorized_keys permissions", ev: file("/home/alice/.ssh/authorized_keys", event.ChangePermissions, ""), want: event.High, reason: ReasonFileChange("/home/alice/.ssh/authorized_keys")},
		{name: "authorized_keys removed", ev: file("/home/alice/.ssh/authorized_keys", event.ChangeRemoved, ""), want: event.High, reason: ReasonFileChange("/home/alice/.ssh/authorized_keys")},
		{name: "ld.so.preload created", ev: file("/etc/ld.so.preload", event.ChangeCreated, ""), want: event.Critical, reason: ReasonPreload},
		{name: "ld.so.preload removed", ev: file("/etc/ld.so.preload", event.ChangeRemoved, ""), want: event.Critical, reason: ReasonPreload},
		{name: "passwd", ev: file("/etc/passwd", event.ChangeModified, ""), want: event.High, reason: ReasonFileChange("/etc/passwd")},
		{name: "shadow", ev: file("/etc/shadow", event.ChangeModified, "modified"), want: event.High, reason: ReasonFileChange("/etc/shadow")},
		{name: "group", ev: file("/etc/group", event.ChangeModified, ""), want: event.High, reason: ReasonFileChange("/etc/group")},
		{name: "gshadow", ev: file("/etc/gshadow", event.ChangeModified, "modified"), want: event.High, reason: ReasonFileChange("/etc/gshadow")},
		{name: "sudoers", ev: file("/etc/sudoers", event.ChangeModified, ""), want: event.High, reason: ReasonFileChange("/etc/sudoers")},
		{name: "sudoers drop-in", ev: file("/etc/sudoers.d/90-ops", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/etc/sudoers.d/90-ops")},
		{name: "sshd config", ev: file("/etc/ssh/sshd_config", event.ChangeModified, ""), want: event.High, reason: ReasonFileChange("/etc/ssh/sshd_config")},
		{name: "sshd drop-in", ev: file("/etc/ssh/sshd_config.d/10-port.conf", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/etc/ssh/sshd_config.d/10-port.conf")},
		{name: "host key", ev: file("/etc/ssh/ssh_host_ed25519_key.pub", event.ChangeModified, ""), want: event.High, reason: ReasonFileChange("/etc/ssh/ssh_host_ed25519_key.pub")},
		{name: "pam", ev: file("/etc/pam.d/sshd", event.ChangeModified, ""), want: event.High, reason: ReasonFileChange("/etc/pam.d/sshd")},
		{name: "crontab", ev: file("/etc/crontab", event.ChangeModified, ""), want: event.High, reason: ReasonFileChange("/etc/crontab")},
		{name: "cron.d", ev: file("/etc/cron.d/backdoor", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/etc/cron.d/backdoor")},
		{name: "cron.daily", ev: file("/etc/cron.daily/updater", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/etc/cron.daily/updater")},
		{name: "a user crontab", ev: file("/var/spool/cron/crontabs/alice", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/var/spool/cron/crontabs/alice")},
		{name: "an at job", ev: file("/var/spool/at/a0001", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/var/spool/at/a0001")},
		{name: "an atjobs entry", ev: file("/var/spool/cron/atjobs/a0002", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/var/spool/cron/atjobs/a0002")},
		{name: "a systemd unit", ev: file("/etc/systemd/system/miner.service", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/etc/systemd/system/miner.service")},
		{name: "a wants link", ev: file("/etc/systemd/system/multi-user.target.wants/miner.service", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/etc/systemd/system/multi-user.target.wants/miner.service")},
		{name: "linger", ev: file("/var/lib/systemd/linger/alice", event.ChangeCreated, ""), want: event.High, reason: ReasonFileChange("/var/lib/systemd/linger/alice")},
		{name: "account tool", ev: event.Event{Kind: event.KindAccountChange, Time: t0, User: "eve", Service: "useradd"}, want: event.High, reason: ReasonAccountChange},
		{name: "motd is not root only", ev: file("/etc/motd", event.ChangeModified, ""), want: event.Info},
		{name: "an unwatched path", ev: file("/srv/app/config.yml", event.ChangeModified, ""), want: event.Info},
		{name: "a path from watch.extra_paths", ev: extraFile("/srv/app/config.yml"), want: event.Medium, reason: ReasonFileChange("/srv/app/config.yml")},
		{name: "a file named like a key", ev: file("/home/alice/authorized_keys.bak", event.ChangeModified, "added 1 key"), want: event.Info},
		{name: "a client ssh config", ev: file("/home/alice/.ssh/config", event.ChangeModified, ""), want: event.Info},
		{name: "a user systemd unit", ev: file("/home/alice/.config/systemd/user/a.service", event.ChangeCreated, ""), want: event.Info},
		{name: "a library outside preload", ev: file("/etc/ld.so.conf.d/x.conf", event.ChangeCreated, ""), want: event.Info},
		{name: "spool outside cron and at", ev: file("/var/spool/mail/alice", event.ChangeModified, ""), want: event.Info},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sink, c := newTestEngine(&fakeEnricher{})
			mustHandle(t, e, tt.ev)
			settle(t, e, c)
			if tt.want == event.Info {
				if len(sink.incidents) != 0 || len(e.digest.others) != 1 {
					t.Fatalf("sent %d, digested %d, want the digest alone", len(sink.incidents), len(e.digest.others))
				}
				return
			}
			if tt.want == event.Medium {
				c.Advance(10 * time.Minute)
				mustTick(t, e)
			}
			if len(sink.incidents) != 1 {
				t.Fatalf("sent %d incidents, want one", len(sink.incidents))
			}
			got := sink.incidents[0]
			if got.Severity != tt.want || !slices.Equal(got.Context.Reasons, []string{tt.reason}) {
				t.Fatalf("got %v %q, want %v %q", got.Severity, got.Context.Reasons, tt.want, tt.reason)
			}
		})
	}
}

func TestKeyInSessionNeedsAnAddedKey(t *testing.T) {
	tests := []struct {
		name     string
		detail   string
		change   event.Change
		critical bool
	}{
		{name: "added", detail: "added 1 key", change: event.ChangeModified, critical: true},
		{name: "unknown detail", change: event.ChangeModified, critical: true},
		{name: "removed only", detail: "removed 1 key", change: event.ChangeModified},
		{name: "permissions", change: event.ChangePermissions},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sink, _ := newTestEngine(&fakeEnricher{})
			mustHandle(t, e, login(t0, "deploy", "203.0.113.9:22", "journal", "publickey"))
			mustHandle(t, e, event.Event{Kind: event.KindFileChange, Time: t0.Add(1), User: "deploy", Path: "/home/deploy/.ssh/authorized_keys", Change: tt.change, Detail: tt.detail})
			last := sink.incidents[len(sink.incidents)-1]
			if critical := last.Severity == event.Critical; critical != tt.critical {
				t.Fatalf("severity %v, want critical %v", last.Severity, tt.critical)
			}
		})
	}
}

func TestStandaloneKey(t *testing.T) {
	tests := []struct {
		ev   event.Event
		want string
	}{
		{event.Event{Kind: event.KindFileChange, Time: t0, Path: "/etc/passwd"}, "file_change/etc/passwd/" + itoa(t0.UnixNano())},
		{event.Event{Kind: event.KindFileChange, Time: t0, User: "root", Path: "/root/.ssh/authorized_keys"}, "file_change/root/.ssh/authorized_keys/" + itoa(t0.UnixNano())},
		{event.Event{Kind: event.KindAccountChange, Time: t0, User: "root"}, "account_change/root/" + itoa(t0.UnixNano())},
	}
	for _, tt := range tests {
		if got := standaloneKey(tt.ev); got != tt.want {
			t.Errorf("standaloneKey(%s %s) = %q, want %q", tt.ev.Kind, tt.ev.Path, got, tt.want)
		}
	}
}
