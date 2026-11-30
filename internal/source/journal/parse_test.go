package journal

import (
	"net/netip"
	"testing"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		id   string
		msg  string
		want event.Event
		ok   bool
	}{
		{
			name: "publickey login",
			id:   "sshd-session",
			msg:  "Accepted publickey for alice from 203.0.113.7 port 51234 ssh2: ED25519 SHA256:abc",
			want: event.Event{Kind: event.KindLogin, Service: "sshd", User: "alice", Remote: netip.MustParseAddrPort("203.0.113.7:51234"), Method: "publickey", Key: event.Key{Type: "ED25519", Fingerprint: "SHA256:abc"}},
			ok:   true,
		},
		{
			name: "password login over ipv6",
			id:   "sshd",
			msg:  "Accepted password for bob from 2001:db8::1 port 22 ssh2",
			want: event.Event{Kind: event.KindLogin, Service: "sshd", User: "bob", Remote: netip.MustParseAddrPort("[2001:db8::1]:22"), Method: "password"},
			ok:   true,
		},
		{
			name: "pam session closed",
			id:   "sshd",
			msg:  "pam_unix(sshd:session): session closed for user alice",
			want: event.Event{Kind: event.KindLogout, Service: "sshd", User: "alice"},
			ok:   true,
		},
		{
			name: "sshd-session disconnect",
			id:   "sshd-session",
			msg:  "Disconnected from user alice 203.0.113.7 port 51234",
			want: event.Event{Kind: event.KindLogout, Service: "sshd", User: "alice", Remote: netip.MustParseAddrPort("203.0.113.7:51234")},
			ok:   true,
		},
		{
			name: "preauth disconnect is not a logout",
			id:   "sshd-session",
			msg:  "Disconnected from authenticating user alice 203.0.113.7 port 51234 [preauth]",
			ok:   false,
		},
		{
			name: "invalid user never carries the name",
			id:   "sshd",
			msg:  "Failed password for invalid user hunter2 from 198.51.100.1 port 4000 ssh2",
			want: event.Event{Kind: event.KindLoginFailure, Service: "sshd", Remote: netip.MustParseAddrPort("198.51.100.1:4000"), Method: "password", UnknownUser: true, Detail: "invalid user"},
			ok:   true,
		},
		{
			name: "invalid user banner",
			id:   "sshd-session",
			msg:  "Invalid user oracle from 198.51.100.2 port 4001",
			want: event.Event{Kind: event.KindLoginFailure, Service: "sshd", Remote: netip.MustParseAddrPort("198.51.100.2:4001"), UnknownUser: true, Detail: "invalid user"},
			ok:   true,
		},
		{
			name: "sudo grant keeps only the program",
			id:   "sudo",
			msg:  "alice : TTY=pts/0 ; PWD=/home/alice ; USER=root ; COMMAND=/usr/bin/curl -H secret-token",
			want: event.Event{Kind: event.KindPrivilegeGrant, Service: "sudo", User: "alice", Target: "root", TTY: "pts/0", Detail: "curl"},
			ok:   true,
		},
		{
			name: "sudo to another user",
			id:   "sudo",
			msg:  "alice : TTY=pts/0 ; PWD=/ ; USER=postgres ; COMMAND=/usr/bin/psql",
			want: event.Event{Kind: event.KindPrivilegeGrant, Service: "sudo", User: "alice", Target: "postgres", TTY: "pts/0", Detail: "psql"},
			ok:   true,
		},
		{
			name: "sudo not in sudoers",
			id:   "sudo",
			msg:  "eve : user NOT in sudoers ; TTY=pts/3 ; PWD=/tmp ; USER=root ; COMMAND=/bin/sh -c id",
			want: event.Event{Kind: event.KindPrivilegeFailure, Service: "sudo", User: "eve", Target: "root", TTY: "pts/3", Detail: "not in sudoers: sh"},
			ok:   true,
		},
		{
			name: "su failure",
			id:   "su",
			msg:  "FAILED SU (to root) eve on pts/3",
			want: event.Event{Kind: event.KindPrivilegeFailure, Service: "su", User: "eve", Target: "root", TTY: "pts/3", Detail: "su refused"},
			ok:   true,
		},
		{
			name: "usermod adds to group",
			id:   "usermod",
			msg:  "add 'deploy' to group 'sudo'",
			want: event.Event{Kind: event.KindAccountChange, Service: "usermod", User: "deploy", Target: "sudo", Detail: "added to group sudo"},
			ok:   true,
		},
		{
			name: "rename keeps the new name out of the target",
			id:   "usermod",
			msg:  "change user name 'deploy' to 'ops'",
			want: event.Event{Kind: event.KindAccountChange, Service: "usermod", User: "deploy", Detail: "account renamed to ops"},
			ok:   true,
		},
		{
			name: "group creation names the group as the target",
			id:   "groupadd",
			msg:  "new group: name=docker, GID=999",
			want: event.Event{Kind: event.KindAccountChange, Service: "groupadd", Target: "docker", Detail: "group created"},
			ok:   true,
		},
		{name: "shadow group line is a duplicate", id: "usermod", msg: "add 'deploy' to shadow group 'sudo'"},
		{name: "sudo session line", id: "sudo", msg: "pam_unix(sudo:session): session opened for user root(uid=0) by alice(uid=1000)"},
		{name: "sshd disconnect", id: "sshd", msg: "Received disconnect from 198.51.100.23 port 40124:11: Bye Bye [preauth]"},
		{name: "unknown identifier", id: "cron", msg: "Accepted publickey for alice from 203.0.113.7 port 1 ssh2"},
		{name: "empty message", id: "sshd", msg: ""},
		{name: "sudo without command", id: "sudo", msg: "alice : TTY=pts/0 ; PWD=/"},
		{name: "spoofed sudo user with spaces", id: "sudo", msg: "a b : TTY=pts/0 ; USER=root ; COMMAND=/bin/ls"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Parse(tt.id, tt.msg)
			if ok != tt.ok {
				t.Fatalf("Parse ok = %v, want %v (event %+v)", ok, tt.ok, got)
			}
			if got != tt.want {
				t.Errorf("Parse =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	for _, id := range Identifiers {
		f.Add(id, "Accepted publickey for alice from 203.0.113.7 port 51234 ssh2: ED25519 SHA256:abc")
	}
	f.Add("sudo", "alice : 3 incorrect password attempts ; TTY=pts/0 ; PWD=/ ; USER=root ; COMMAND=/bin/ls")
	f.Add("su", "(to root) alice on pts/0")
	f.Add("useradd", "new user: name=bob, UID=1001")
	f.Add("sshd", "pam_unix(sshd:auth): authentication failure; rhost=::1 user=root")
	f.Fuzz(func(t *testing.T, id, msg string) {
		ev, ok := Parse(id, msg)
		if !ok {
			if ev != (event.Event{}) {
				t.Fatalf("rejected message returned a non-zero event: %+v", ev)
			}
			return
		}
		if ev.Kind == "" || ev.Service == "" {
			t.Fatalf("accepted message without kind or service: %+v", ev)
		}
		if ev.Detail == detailInvalidUser && ev.User != "" {
			t.Fatalf("invalid user leaked a name: %q", ev.User)
		}
	})
}

func FuzzParseEntry(f *testing.F) {
	f.Add([]byte(`{"MESSAGE":"x","__CURSOR":"c","_PID":"1","__REALTIME_TIMESTAMP":"1"}`))
	f.Add([]byte(`{"MESSAGE":[104,105]}`))
	f.Add([]byte(`{"MESSAGE":null}`))
	f.Fuzz(func(_ *testing.T, line []byte) {
		e, err := parseEntry(line)
		if err != nil {
			return
		}
		_ = e.time()
		_ = e.pid()
		_, _ = toEvent(e)
	})
}
