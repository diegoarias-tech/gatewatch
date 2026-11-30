package rules

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

type pendingStep struct {
	wait time.Duration
	ev   event.Event
}

var tick = event.Event{}

func change(at time.Duration, user, p string) event.Event {
	return event.Event{Kind: event.KindFileChange, Time: t0.Add(at), User: user, Path: p, Change: event.ChangeModified}
}

func sudo(at time.Duration, user string) event.Event {
	return event.Event{Kind: event.KindPrivilegeGrant, Time: t0.Add(at), User: user, Target: "root", Service: "sudo"}
}

func summary(inc event.Incident) string {
	parts := []string{string(inc.State), inc.Severity.String() + ":"}
	for _, ev := range inc.Events {
		if ev.Path != "" {
			parts = append(parts, ev.Path)
			continue
		}
		parts = append(parts, string(ev.Kind))
	}
	return strings.Join(parts, " ")
}

func TestRootChangesWaitForTheSession(t *testing.T) {
	newKey := change(10*time.Second, "root", "/root/.ssh/authorized_keys")
	newKey.Detail = "added 1 key"
	tests := []struct {
		name    string
		steps   []pendingStep
		want    []string
		pending int
	}{
		{
			name: "a change before the sudo joins the session",
			steps: []pendingStep{
				{ev: login(t0, "diego", "203.0.113.9:22", "journal", "publickey")},
				{wait: 10 * time.Second, ev: change(10*time.Second, "", "/etc/passwd")},
				{wait: 2 * time.Second, ev: sudo(9*time.Second, "diego")},
			},
			want: []string{"open high: login", "updated high: login privilege_grant /etc/passwd"},
		},
		{
			name: "a change after the grace period goes standalone",
			steps: []pendingStep{
				{ev: login(t0, "diego", "203.0.113.9:22", "journal", "publickey")},
				{wait: 10 * time.Second, ev: change(10*time.Second, "", "/etc/passwd")},
				{wait: 4 * time.Second, ev: sudo(9*time.Second, "diego")},
			},
			want: []string{"open high: login", "open high: /etc/passwd", "updated high: login privilege_grant"},
		},
		{
			name: "a root login absorbs pending changes",
			steps: []pendingStep{
				{ev: change(0, "", "/etc/sudoers.d/ops")},
				{wait: time.Second, ev: login(t0.Add(time.Second), "root", "203.0.113.9:22", "journal", "publickey")},
			},
			want: []string{"open high: login", "updated high: login /etc/sudoers.d/ops"},
		},
		{
			name: "pending changes join in time order and a new key escalates",
			steps: []pendingStep{
				{ev: login(t0, "diego", "203.0.113.9:22", "journal", "publickey")},
				{wait: 10 * time.Second, ev: change(11*time.Second, "", "/etc/sudoers.d/ops")},
				{wait: 100 * time.Millisecond, ev: newKey},
				{wait: 100 * time.Millisecond, ev: event.Event{Kind: event.KindAccountChange, Time: t0.Add(10500 * time.Millisecond), User: "root", Service: "useradd"}},
				{wait: time.Second, ev: sudo(9*time.Second, "diego")},
			},
			want: []string{
				"open high: login",
				"updated critical: login privilege_grant /root/.ssh/authorized_keys account_change /etc/sudoers.d/ops",
			},
		},
		{
			name: "tick flushes expired pending changes",
			steps: []pendingStep{
				{ev: change(0, "", "/etc/passwd")},
				{wait: time.Second, ev: tick},
				{wait: 3 * time.Second, ev: tick},
			},
			want: []string{"open high: /etc/passwd"},
		},
		{
			name: "a change still in the grace period waits",
			steps: []pendingStep{
				{ev: change(0, "", "/etc/passwd")},
				{wait: 2 * time.Second, ev: tick},
			},
			pending: 1,
		},
		{
			name: "a change by an account with no session goes standalone after the grace period",
			steps: []pendingStep{
				{ev: event.Event{Kind: event.KindFileChange, Time: t0, User: "alice", Path: "/home/alice/.ssh/authorized_keys", Change: event.ChangeModified, Detail: "added 1 key"}},
				{wait: 4 * time.Second, ev: tick},
			},
			want: []string{"open critical: /home/alice/.ssh/authorized_keys"},
		},
		{
			name: "a sudo outside a session leaves pending changes alone",
			steps: []pendingStep{
				{ev: change(0, "", "/etc/passwd")},
				{wait: time.Second, ev: sudo(time.Second, "bob")},
			},
			pending: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sent := play(t, tt.steps)
			var got []string
			for _, inc := range sent {
				got = append(got, summary(inc))
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("sent\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
			if len(e.pending) != tt.pending {
				t.Fatalf("pending %d, want %d", len(e.pending), tt.pending)
			}
		})
	}
}

func TestOtherAccountsChangesJoinRootSessions(t *testing.T) {
	key := func(at time.Duration, owner string) event.Event {
		ev := change(at, owner, "/home/"+owner+"/.ssh/authorized_keys")
		ev.Detail = "added 1 key"
		return ev
	}
	tests := []struct {
		name  string
		steps []pendingStep
		want  []string
	}{
		{
			name: "a root session claims another account's new key and escalates",
			steps: []pendingStep{
				{ev: login(t0, "gwtester", "203.0.113.9:22", "journal", "publickey")},
				{wait: 3 * time.Second, ev: sudo(3*time.Second, "gwtester")},
				{wait: 5 * time.Second, ev: key(8*time.Second, "gwtest2")},
			},
			want: []string{
				"gwtester open high: login",
				"gwtester updated high: login privilege_grant",
				"gwtester updated critical: login privilege_grant /home/gwtest2/.ssh/authorized_keys",
			},
		},
		{
			name: "another account's key waits for the sudo that comes after it",
			steps: []pendingStep{
				{ev: login(t0, "gwtester", "203.0.113.9:22", "journal", "publickey")},
				{wait: 8 * time.Second, ev: key(8*time.Second, "gwtest2")},
				{wait: time.Second, ev: sudo(7*time.Second, "gwtester")},
			},
			want: []string{
				"gwtester open high: login",
				"gwtester updated critical: login privilege_grant /home/gwtest2/.ssh/authorized_keys",
			},
		},
		{
			name: "the owner's own session wins over a root session",
			steps: []pendingStep{
				{ev: login(t0, "root", "198.51.100.4:22", "journal", "publickey")},
				{wait: time.Second, ev: login(t0.Add(time.Second), "alice", "203.0.113.9:22", "journal", "publickey")},
				{wait: time.Second, ev: key(2*time.Second, "alice")},
			},
			want: []string{
				"root open high: login",
				"alice open high: login",
				"alice updated critical: login /home/alice/.ssh/authorized_keys",
			},
		},
		{
			name: "a session that never became root leaves another account's change standalone",
			steps: []pendingStep{
				{ev: login(t0, "gwtester", "203.0.113.9:22", "journal", "publickey")},
				{wait: 8 * time.Second, ev: key(8*time.Second, "gwtest2")},
				{wait: 4 * time.Second, ev: tick},
			},
			want: []string{
				"gwtester open high: login",
				"gwtest2 open critical: /home/gwtest2/.ssh/authorized_keys",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, sent := play(t, tt.steps)
			var got []string
			for _, inc := range sent {
				got = append(got, inc.Events[0].User+" "+summary(inc))
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("sent\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestAccountFilesEchoAnAccountChange(t *testing.T) {
	useradd := func(at time.Duration) event.Event {
		return event.Event{Kind: event.KindAccountChange, Time: t0.Add(at), User: "gwtest2", Detail: "account created"}
	}
	in := login(t0, "gwtester", "203.0.113.9:22", "journal", "publickey")
	tests := []struct {
		name  string
		steps []pendingStep
		want  []string
	}{
		{
			name: "the account files after an account change add nothing to the session",
			steps: []pendingStep{
				{ev: in},
				{wait: 3 * time.Second, ev: sudo(3*time.Second, "gwtester")},
				{wait: time.Second, ev: useradd(4 * time.Second)},
				{ev: change(4*time.Second, "", "/etc/passwd")},
				{ev: change(4*time.Second, "", "/etc/shadow")},
				{wait: time.Second, ev: change(5*time.Second, "", "/etc/group")},
				{ev: change(5*time.Second, "", "/etc/gshadow")},
			},
			want: []string{"open high: login", "updated high: login privilege_grant", "updated high: login privilege_grant account_change"},
		},
		{
			name: "held account files absorbed with their account change are dropped",
			steps: []pendingStep{
				{ev: in},
				{wait: 4 * time.Second, ev: useradd(4 * time.Second)},
				{ev: change(4*time.Second, "", "/etc/passwd")},
				{wait: time.Second, ev: sudo(3*time.Second, "gwtester")},
			},
			want: []string{"open high: login", "updated high: login privilege_grant account_change"},
		},
		{
			name: "account files in a session with no account change stay visible",
			steps: []pendingStep{
				{ev: in},
				{wait: 3 * time.Second, ev: sudo(3*time.Second, "gwtester")},
				{wait: time.Second, ev: change(4*time.Second, "", "/etc/passwd")},
			},
			want: []string{"open high: login", "updated high: login privilege_grant", "updated high: login privilege_grant /etc/passwd"},
		},
		{
			name: "an account file long after the account change stays visible",
			steps: []pendingStep{
				{ev: in},
				{wait: 3 * time.Second, ev: sudo(3*time.Second, "gwtester")},
				{wait: time.Second, ev: useradd(4 * time.Second)},
				{wait: 6 * time.Second, ev: change(10*time.Second, "", "/etc/passwd")},
			},
			want: []string{
				"open high: login",
				"updated high: login privilege_grant",
				"updated high: login privilege_grant account_change",
				"updated high: login privilege_grant account_change /etc/passwd",
			},
		},
		{
			name: "another file next to an account change stays visible",
			steps: []pendingStep{
				{ev: in},
				{wait: 3 * time.Second, ev: sudo(3*time.Second, "gwtester")},
				{wait: time.Second, ev: useradd(4 * time.Second)},
				{ev: change(4*time.Second, "", "/etc/sudoers.d/gwtest2")},
			},
			want: []string{
				"open high: login",
				"updated high: login privilege_grant",
				"updated high: login privilege_grant account_change",
				"updated high: login privilege_grant account_change /etc/sudoers.d/gwtest2",
			},
		},
		{
			name: "outside a session the account files still alert",
			steps: []pendingStep{
				{ev: useradd(0)},
				{ev: change(0, "", "/etc/passwd")},
				{wait: 4 * time.Second, ev: tick},
			},
			want: []string{"open high: account_change", "open high: /etc/passwd"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, sent := play(t, tt.steps)
			var got []string
			for _, inc := range sent {
				got = append(got, summary(inc))
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("sent\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func play(t *testing.T, steps []pendingStep) (*Engine, []event.Incident) {
	t.Helper()
	e, sink, c := newTestEngine(&fakeEnricher{})
	for _, s := range steps {
		c.Advance(s.wait)
		if s.ev.Kind == "" {
			mustTick(t, e)
			continue
		}
		mustHandle(t, e, s.ev)
	}
	return e, sink.incidents
}

func TestPendingIsBounded(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	for i := range maxPending + 1 {
		mustHandle(t, e, change(time.Duration(i), "", "/etc/passwd"))
	}
	if len(e.pending) != maxPending || len(sink.incidents) != 1 || !sink.incidents[0].Opened.Equal(t0) {
		t.Fatalf("pending %d, sent %d, want %d held and the oldest sent", len(e.pending), len(sink.incidents), maxPending)
	}
}

func TestNegativeGraceNeverHolds(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	e.opts.RootGrace = -1
	mustHandle(t, e, change(0, "", "/etc/passwd"))
	if len(sink.incidents) != 1 || len(e.pending) != 0 {
		t.Fatalf("sent %d, pending %d, want sent at once", len(sink.incidents), len(e.pending))
	}
}

func TestDrainSendsHeldChanges(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, change(0, "", "/etc/passwd"))
	if err := e.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sink.incidents) != 1 || len(e.pending) != 0 {
		t.Fatalf("sent %d, pending %d, want the held change sent", len(sink.incidents), len(e.pending))
	}
}
