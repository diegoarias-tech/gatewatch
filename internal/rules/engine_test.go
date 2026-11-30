package rules

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

func TestRouting(t *testing.T) {
	quiet := netip.MustParsePrefix("10.0.0.0/8")
	tests := []struct {
		name     string
		enricher fakeEnricher
		before   []event.Event
		ev       event.Event
		want     []event.Severity
		medium   int
		digested bool
	}{
		{name: "login after failures is critical", before: []event.Event{failed(t0.Add(-5*time.Minute), "root", "203.0.113.9:4000")}, ev: login(t0, "diego", "203.0.113.9:22", "journal", "publickey"), want: []event.Severity{event.Critical}},
		{name: "failures older than 15 minutes do not count", before: []event.Event{failed(t0.Add(-16*time.Minute), "root", "203.0.113.9:4000")}, ev: login(t0, "diego", "203.0.113.9:22", "journal", "publickey"), want: []event.Severity{event.High}},
		{name: "password on key-only host is critical", enricher: fakeEnricher{keyOnly: true}, ev: login(t0, "diego", "203.0.113.9:22", "journal", "password"), want: []event.Severity{event.Critical}},
		{name: "key login on key-only host is high", enricher: fakeEnricher{keyOnly: true}, ev: login(t0, "diego", "203.0.113.9:22", "journal", "publickey"), want: []event.Severity{event.High}},
		{name: "login outside quiet networks is high", enricher: fakeEnricher{quiet: quiet}, ev: login(t0, "diego", "203.0.113.9:22", "journal", "publickey"), want: []event.Severity{event.High}},
		{name: "login from a quiet network goes to the digest", enricher: fakeEnricher{quiet: quiet}, ev: login(t0, "diego", "10.1.2.3:22", "journal", "publickey"), digested: true},
		{name: "privilege refusal is high", ev: event.Event{Kind: event.KindPrivilegeFailure, Time: t0, User: "bob", Service: "sudo"}, want: []event.Severity{event.High}},
		{name: "account change is high", ev: event.Event{Kind: event.KindAccountChange, Time: t0, User: "root", Detail: "useradd eve"}, want: []event.Severity{event.High}},
		{name: "sshd config change is high", ev: event.Event{Kind: event.KindFileChange, Time: t0, Path: "/etc/ssh/sshd_config", Change: event.ChangeModified}, want: []event.Severity{event.High}},
		{name: "sudoers change is high", ev: event.Event{Kind: event.KindFileChange, Time: t0, Path: "/etc/sudoers.d/ops", Change: event.ChangeCreated}, want: []event.Severity{event.High}},
		{name: "other file change goes to the digest", ev: event.Event{Kind: event.KindFileChange, Time: t0, Path: "/etc/motd", Change: event.ChangeModified}, digested: true},
		{name: "new port is batched", ev: event.Event{Kind: event.KindPortOpen, Time: t0, Port: 8080, Proto: "tcp"}, medium: 1},
		{name: "unclean boot is batched", ev: event.Event{Kind: event.KindBoot, Time: t0, Detail: event.BootUnclean}, medium: 1},
		{name: "clean boot goes to the digest", ev: event.Event{Kind: event.KindBoot, Time: t0, Detail: event.BootClean}, digested: true},
		{name: "failed login goes to the digest", ev: failed(t0, "root", "198.51.100.7:5000"), digested: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			en := tt.enricher
			e, sink, c := newTestEngine(&en)
			for _, ev := range tt.before {
				mustHandle(t, e, ev)
			}
			sink.incidents = nil
			mustHandle(t, e, tt.ev)
			settle(t, e, c)
			if got := severities(sink.incidents); !slices.Equal(got, tt.want) {
				t.Fatalf("sent at once %v, want %v", got, tt.want)
			}
			if len(e.medium) != tt.medium {
				t.Fatalf("medium batch %d, want %d", len(e.medium), tt.medium)
			}
			digested := len(e.digest.others) > 0 || e.digest.total > len(tt.before)
			if digested != tt.digested {
				t.Fatalf("digested %v, want %v", digested, tt.digested)
			}
		})
	}
}

func TestMediumFlushesOnSchedule(t *testing.T) {
	e, sink, c := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, event.Event{Kind: event.KindPortOpen, Time: t0, Port: 8080, Proto: "tcp"})
	c.Advance(9 * time.Minute)
	mustTick(t, e)
	if len(sink.incidents) != 0 {
		t.Fatalf("medium sent before medium_every: %d", len(sink.incidents))
	}
	c.Advance(time.Minute)
	mustTick(t, e)
	if len(sink.incidents) != 1 || sink.incidents[0].Severity != event.Medium {
		t.Fatalf("want one medium incident, got %+v", sink.incidents)
	}
}

func TestSessionCorrelation(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, login(t0, "diego", "203.0.113.9:22", "journal", "publickey"))
	key := sink.incidents[0].Key
	if key != "login/diego/203.0.113.9/"+itoa(t0.Unix()) {
		t.Fatalf("key %q", key)
	}
	mustHandle(t, e, event.Event{Kind: event.KindPrivilegeGrant, Time: t0.Add(time.Minute), User: "diego", Target: "root", Service: "sudo"})
	mustHandle(t, e, event.Event{Kind: event.KindPortOpen, Time: t0.Add(2 * time.Minute), User: "root", Port: 4444, Proto: "tcp"})
	mustHandle(t, e, event.Event{Kind: event.KindFileChange, Time: t0.Add(3 * time.Minute), User: "root", Path: "/root/.ssh/authorized_keys", Change: event.ChangeModified})
	mustHandle(t, e, event.Event{Kind: event.KindPrivilegeGrant, Time: t0.Add(16 * time.Minute), User: "diego", Target: "root", Service: "sudo"})

	if len(sink.incidents) != 4 {
		t.Fatalf("want open and three updates, got %d", len(sink.incidents))
	}
	for i, inc := range sink.incidents[1:] {
		if inc.Key != key || inc.State != event.StateUpdated || len(inc.Events) != i+2 {
			t.Fatalf("update %d: key %q state %s events %d", i, inc.Key, inc.State, len(inc.Events))
		}
	}
	last := sink.incidents[3]
	if last.Severity != event.Critical || !slices.Contains(last.Context.Reasons, "a new key was added to authorized_keys during this session") {
		t.Fatalf("authorized_keys did not escalate: %v %v", last.Severity, last.Context.Reasons)
	}
	if len(sink.incidents[0].Events) != 1 {
		t.Fatal("an update mutated an incident already sent")
	}
	if len(e.medium) != 0 {
		t.Fatal("a port opened by the session was also batched on its own")
	}
}

func TestSessionIgnoresOtherUsers(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, login(t0, "diego", "203.0.113.9:22", "journal", "publickey"))
	mustHandle(t, e, event.Event{Kind: event.KindPrivilegeFailure, Time: t0.Add(time.Minute), User: "bob", Service: "sudo"})
	if len(sink.incidents) != 2 || sink.incidents[1].State != event.StateOpen || sink.incidents[1].Key == sink.incidents[0].Key {
		t.Fatalf("another user's event joined the session: %+v", sink.incidents)
	}
}

func TestSessionClaims(t *testing.T) {
	sudo := event.Event{Kind: event.KindPrivilegeGrant, Time: t0.Add(time.Minute), User: "deploy", Target: "root", Service: "sudo"}
	at := t0.Add(2 * time.Minute)
	tests := []struct {
		name   string
		before []event.Event
		ev     event.Event
		joins  bool
	}{
		{name: "a key added to the session's own account", ev: event.Event{Kind: event.KindFileChange, Time: at, User: "deploy", Path: "/home/deploy/.ssh/authorized_keys", Change: event.ChangeModified}, joins: true},
		{name: "a sudoers change after sudo to root", before: []event.Event{sudo}, ev: event.Event{Kind: event.KindFileChange, Time: at, Path: "/etc/sudoers.d/90-x", Change: event.ChangeCreated}, joins: true},
		{name: "a sudoers change without root", ev: event.Event{Kind: event.KindFileChange, Time: at, Path: "/etc/sudoers.d/90-x", Change: event.ChangeCreated}},
		{name: "an account created after sudo to root", before: []event.Event{sudo}, ev: event.Event{Kind: event.KindAccountChange, Time: at, User: "bob", Detail: "account created"}, joins: true},
		{name: "an account created without root", ev: event.Event{Kind: event.KindAccountChange, Time: at, User: "bob", Detail: "account created"}},
		{name: "a key for root without root", ev: event.Event{Kind: event.KindFileChange, Time: at, User: "root", Path: "/root/.ssh/authorized_keys", Change: event.ChangeModified}},
		{name: "another account's key", ev: event.Event{Kind: event.KindFileChange, Time: at, User: "alice", Path: "/home/alice/.ssh/authorized_keys", Change: event.ChangeModified}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sink, _ := newTestEngine(&fakeEnricher{})
			mustHandle(t, e, login(t0, "deploy", "203.0.113.9:22", "journal", "publickey"))
			for _, ev := range tt.before {
				mustHandle(t, e, ev)
			}
			mustHandle(t, e, tt.ev)
			joined := false
			for _, inc := range sink.incidents[1:] {
				if inc.Key == sink.incidents[0].Key && slices.ContainsFunc(inc.Events, func(x event.Event) bool { return x.Kind == tt.ev.Kind && x.Path == tt.ev.Path && x.User == tt.ev.User }) {
					joined = true
				}
			}
			if joined != tt.joins {
				t.Fatalf("joined the session = %v, want %v", joined, tt.joins)
			}
		})
	}
}

func TestDedupeJournalAndPAM(t *testing.T) {
	tests := []struct {
		name  string
		delay time.Duration
		src   string
		addr  string
		want  int
	}{
		{name: "same login from pam inside 10s", delay: 3 * time.Second, src: "pam", addr: "203.0.113.9:22", want: 1},
		{name: "pam reported first, journal later", delay: -4 * time.Second, src: "pam", addr: "203.0.113.9:22", want: 1},
		{name: "after 10s it is a new login", delay: 11 * time.Second, src: "pam", addr: "203.0.113.9:22", want: 2},
		{name: "other address is a new login", delay: time.Second, src: "pam", addr: "198.51.100.1:22", want: 2},
		{name: "same source twice is two logins", delay: time.Second, src: "journal", addr: "203.0.113.9:22", want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sink, _ := newTestEngine(&fakeEnricher{})
			mustHandle(t, e, login(t0, "diego", "203.0.113.9:22", "journal", "publickey"))
			mustHandle(t, e, login(t0.Add(tt.delay), "diego", tt.addr, tt.src, "publickey"))
			if len(sink.incidents) != tt.want {
				t.Fatalf("got %d incidents, want %d", len(sink.incidents), tt.want)
			}
		})
	}
}

func TestPriorFailuresReason(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{knownNet: true})
	for i := range 41 {
		mustHandle(t, e, failed(t0.Add(-10*time.Minute+time.Duration(i)*time.Second*2), "root", "203.0.113.9:"+strconv.Itoa(4000+i)))
	}
	sink.incidents = nil
	mustHandle(t, e, login(t0, "diego", "203.0.113.9:22", "journal", "publickey"))
	got := sink.incidents[0].Context.Reasons
	if !slices.Equal(got, []string{"41 failed attempts from this address in the last 15 minutes"}) {
		t.Fatalf("reasons %q", got)
	}
}

func TestFirstFromNetworkReason(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, login(t0, "diego", "203.0.113.9:22", "journal", "publickey"))
	if got := sink.incidents[0].Context.Reasons; !slices.Contains(got, "first login from this network") {
		t.Fatalf("reasons %q", got)
	}
}

func TestFailureSpike(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	for i := range 20 {
		mustHandle(t, e, failed(t0.Add(time.Duration(i)*time.Second), "root", "198.51.100.7:"+strconv.Itoa(5000+i)))
	}
	if len(sink.incidents) != 1 || sink.incidents[0].Severity != event.High || !strings.HasPrefix(sink.incidents[0].Key, "spike/") {
		t.Fatalf("want one high spike, got %+v", sink.incidents)
	}
	for i := range 10 {
		mustHandle(t, e, failed(t0.Add(9*time.Minute+time.Duration(i)*time.Second), "root", "198.51.100.7:"+strconv.Itoa(6000+i)))
	}
	if len(sink.incidents) != 1 {
		t.Fatalf("spike repeated inside the quiet period: %d", len(sink.incidents))
	}
	for i := range 10 {
		mustHandle(t, e, failed(t0.Add(11*time.Minute+time.Duration(i)*time.Second), "root", "198.51.100.7:"+strconv.Itoa(7000+i)))
	}
	if len(sink.incidents) != 2 {
		t.Fatalf("want a second spike after the quiet period, got %d", len(sink.incidents))
	}
}

func TestSpikeNeedsMoreThanThreshold(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	for i := range 5 {
		mustHandle(t, e, failed(t0.Add(time.Duration(i)*time.Second), "root", "198.51.100.7:"+strconv.Itoa(5000+i)))
	}
	if len(sink.incidents) != 0 {
		t.Fatalf("spike raised at the threshold, want only above it")
	}
}

func TestDigestGroupsFailuresAndHidesInvalidUsers(t *testing.T) {
	e, sink, c := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, failed(t0, "root", "198.51.100.7:5000"))
	mustHandle(t, e, failedUnknown(t0.Add(time.Second), "198.51.100.7:5001"))
	mustHandle(t, e, failed(t0.Add(2*time.Second), "root", "192.0.2.4:6000"))
	c.Advance(time.Hour)
	mustTick(t, e)
	if len(sink.digests) != 1 {
		t.Fatalf("want one digest, got %d", len(sink.digests))
	}
	d := sink.digests[0]
	if d.Total != 3 || len(d.Failures) != 2 {
		t.Fatalf("total %d groups %d", d.Total, len(d.Failures))
	}
	g := d.Failures[0]
	if g.Remote != netip.MustParseAddr("198.51.100.7") || g.Attempts != 2 || g.Invalid != 1 || !slices.Equal(g.Accounts, []string{"root"}) {
		t.Fatalf("group %+v", g)
	}
	c.Advance(time.Hour)
	mustTick(t, e)
	if len(sink.digests) != 1 {
		t.Fatal("an empty digest was sent")
	}
}

func TestStateExpires(t *testing.T) {
	e, _, c := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, login(t0, "diego", "203.0.113.9:22", "journal", "publickey"))
	mustHandle(t, e, failed(t0, "root", "198.51.100.7:5000"))
	c.Advance(20 * time.Minute)
	mustTick(t, e)
	if len(e.sessions) != 1 {
		t.Fatalf("sessions %d after 20 minutes, want the session kept for its logout", len(e.sessions))
	}
	c.Advance(24 * time.Hour)
	mustTick(t, e)
	if len(e.sessions) != 0 || len(e.failures.byAddr) != 0 || len(e.failures.recent) != 0 || len(e.failures.unpaired) != 0 || len(e.failures.conns) != 0 {
		t.Fatalf("state kept: sessions %d addrs %d recent %d unpaired %d conns %d", len(e.sessions), len(e.failures.byAddr), len(e.failures.recent), len(e.failures.unpaired), len(e.failures.conns))
	}
}

func TestOneAttemptLoggedTwiceCountsOnce(t *testing.T) {
	const pam, sshd = "198.51.100.7:0", "198.51.100.7:5000"
	tests := []struct {
		name     string
		events   []event.Event
		attempts int
		accounts []string
		invalid  int
	}{
		{name: "pam then sshd", events: []event.Event{failed(t0, "root", pam), failed(t0.Add(time.Second), "root", sshd)}, attempts: 1, accounts: []string{"root"}},
		{name: "unknown user keeps its invalid mark", events: []event.Event{failed(t0, "", pam), failedUnknown(t0.Add(time.Second), sshd)}, attempts: 1, invalid: 1},
		{name: "more than 2s apart is two attempts", events: []event.Event{failed(t0, "root", pam), failed(t0.Add(3*time.Second), "root", sshd)}, attempts: 2, accounts: []string{"root"}},
		{name: "two sshd lines are two attempts", events: []event.Event{failed(t0, "root", sshd), failed(t0.Add(time.Second), "root", "198.51.100.7:5001")}, attempts: 2, accounts: []string{"root"}},
		{name: "two pam lines pair with two sshd lines", events: []event.Event{
			failed(t0, "root", pam), failed(t0, "admin", pam),
			failed(t0.Add(time.Second), "admin", sshd), failed(t0.Add(time.Second), "root", "198.51.100.7:5001"),
		}, attempts: 2, accounts: []string{"root", "admin"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sink, c := newTestEngine(&fakeEnricher{})
			for _, ev := range tt.events {
				mustHandle(t, e, ev)
			}
			c.Advance(time.Hour)
			mustTick(t, e)
			if len(sink.digests) != 1 || len(sink.digests[0].Failures) != 1 {
				t.Fatalf("digests %+v", sink.digests)
			}
			g := sink.digests[0].Failures[0]
			if g.Attempts != tt.attempts || g.Invalid != tt.invalid || !slices.Equal(g.Accounts, tt.accounts) || sink.digests[0].Total != tt.attempts {
				t.Fatalf("group %+v, want %d attempts, accounts %v, %d invalid", g, tt.attempts, tt.accounts, tt.invalid)
			}
		})
	}
}

func TestConcurrentHandle(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	done := make(chan struct{})
	for i := range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			for j := range 50 {
				_ = e.Handle(context.Background(), failed(t0.Add(time.Duration(i*50+j)*time.Millisecond), "root", "198.51.100.7:"+strconv.Itoa(5000+i*50+j)))
				_ = e.Tick(context.Background())
			}
		}()
	}
	for range 8 {
		<-done
	}
	if len(sink.incidents) != 1 {
		t.Fatalf("want exactly one spike, got %d", len(sink.incidents))
	}
}

func mustHandle(t *testing.T, e *Engine, ev event.Event) {
	t.Helper()
	if err := e.Handle(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
}

func mustTick(t *testing.T, e *Engine) {
	t.Helper()
	if err := e.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// settle lets the root grace period pass so held events are handled standalone.
func settle(t *testing.T, e *Engine, c *clock) {
	t.Helper()
	c.Advance(defaultRootGrace + time.Second)
	mustTick(t, e)
}

func severities(incs []event.Incident) []event.Severity {
	var out []event.Severity
	for _, inc := range incs {
		out = append(out, inc.Severity)
	}
	return out
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestRunTicksUntilCancelled(t *testing.T) {
	e, sink, c := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, event.Event{Kind: event.KindPortOpen, Time: t0, Port: 8080, Proto: "tcp"})
	c.Advance(10 * time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	tick := make(chan time.Time)
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx, tick) }()
	tick <- c.Now()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.incidents) != 1 {
		t.Fatalf("want the batched incident sent on tick, got %d", len(sink.incidents))
	}
}

func TestLogoutClosesItsSession(t *testing.T) {
	withPID := func(ev event.Event, pid int) event.Event {
		ev.PID = pid
		return ev
	}
	logout := func(user, addr string, pid int) event.Event {
		ev := event.Event{Kind: event.KindLogout, Time: t0.Add(6*time.Minute + 12*time.Second), Source: "journal", User: user, PID: pid}
		if addr != "" {
			ev.Remote = remote(addr)
		}
		return ev
	}
	tests := []struct {
		name   string
		login  event.Event
		logout event.Event
		closed bool
	}{
		{name: "same remote closes", login: login(t0, "diego", "203.0.113.9:51234", "journal", "publickey"), logout: logout("diego", "203.0.113.9:51234", 0), closed: true},
		{name: "same pid closes", login: withPID(login(t0, "diego", "203.0.113.9:51234", "journal", "publickey"), 812), logout: logout("diego", "", 812), closed: true},
		{name: "remote without a port closes", login: login(t0, "diego", "203.0.113.9:0", "pam", "publickey"), logout: logout("diego", "203.0.113.9:51234", 0), closed: true},
		{name: "user alone closes the only session", login: login(t0, "diego", "203.0.113.9:51234", "journal", "publickey"), logout: logout("diego", "", 0), closed: true},
		{name: "another user does not close", login: login(t0, "diego", "203.0.113.9:51234", "journal", "publickey"), logout: logout("alice", "203.0.113.9:51234", 0)},
		{name: "another port does not close", login: login(t0, "diego", "203.0.113.9:51234", "journal", "publickey"), logout: logout("diego", "203.0.113.9:51235", 0)},
		{name: "another pid does not close", login: withPID(login(t0, "diego", "203.0.113.9:51234", "journal", "publickey"), 812), logout: logout("diego", "", 813)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sink, _ := newTestEngine(&fakeEnricher{})
			mustHandle(t, e, tt.login)
			mustHandle(t, e, tt.logout)
			if !tt.closed {
				if len(sink.incidents) != 1 || len(e.sessions) != 1 {
					t.Fatalf("sent %d, sessions %d, want the login alone and its session kept", len(sink.incidents), len(e.sessions))
				}
				return
			}
			if len(sink.incidents) != 2 {
				t.Fatalf("sent %d incidents, want the login and its close", len(sink.incidents))
			}
			got := sink.incidents[1]
			if got.State != event.StateClosed || got.Key != sink.incidents[0].Key || got.Events[len(got.Events)-1].Kind != event.KindLogout {
				t.Fatalf("close %+v, want the same incident closed with the logout last", got)
			}
			if len(e.sessions) != 0 {
				t.Fatalf("%d sessions left, want the closed one forgotten", len(e.sessions))
			}
		})
	}
}

func TestClosedCriticalStaysCritical(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{keyOnly: true})
	mustHandle(t, e, login(t0, "diego", "203.0.113.9:51234", "journal", "password"))
	mustHandle(t, e, event.Event{Kind: event.KindLogout, Time: t0.Add(time.Minute), User: "diego", Remote: remote("203.0.113.9:51234")})
	if len(sink.incidents) != 2 || sink.incidents[1].Severity != event.Critical || sink.incidents[1].State != event.StateClosed {
		t.Fatalf("got %+v, want a closed critical incident", sink.incidents)
	}
}

func TestLogoutAfterCloseIsIgnored(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, login(t0, "diego", "203.0.113.9:51234", "journal", "publickey"))
	bye := event.Event{Kind: event.KindLogout, Time: t0.Add(time.Minute), User: "diego", Remote: remote("203.0.113.9:51234")}
	mustHandle(t, e, bye)
	mustHandle(t, e, event.Event{Kind: event.KindLogout, Time: t0.Add(time.Minute), User: "diego"})
	mustHandle(t, e, event.Event{Kind: event.KindPrivilegeGrant, Time: t0.Add(2 * time.Minute), User: "diego", Target: "root"})
	if len(sink.incidents) != 2 || len(e.digest.others) != 1 {
		t.Fatalf("sent %d, digested %d, want the login, its close, and the later sudo outside any session", len(sink.incidents), len(e.digest.others))
	}
}

func TestQuietLogoutSendsNothing(t *testing.T) {
	e, sink, _ := newTestEngine(&fakeEnricher{quiet: netip.MustParsePrefix("10.0.0.0/8")})
	mustHandle(t, e, login(t0, "diego", "10.1.2.3:51234", "journal", "publickey"))
	mustHandle(t, e, event.Event{Kind: event.KindLogout, Time: t0.Add(time.Minute), User: "diego", Remote: remote("10.1.2.3:51234")})
	if len(sink.incidents) != 0 || len(e.sessions) != 0 {
		t.Fatalf("sent %d, sessions %d, want nothing sent and the session forgotten", len(sink.incidents), len(e.sessions))
	}
}

func TestLongSessionStillCloses(t *testing.T) {
	e, sink, c := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, login(t0, "diego", "203.0.113.9:51234", "journal", "publickey"))
	c.Advance(3 * time.Hour)
	mustTick(t, e)
	mustHandle(t, e, event.Event{Kind: event.KindPrivilegeGrant, Time: t0.Add(3 * time.Hour), User: "diego", Target: "root"})
	mustHandle(t, e, event.Event{Kind: event.KindLogout, Time: t0.Add(3 * time.Hour), User: "diego", Remote: remote("203.0.113.9:51234")})
	if len(sink.incidents) != 2 || sink.incidents[1].State != event.StateClosed || len(sink.incidents[1].Events) != 2 {
		t.Fatalf("got %+v, want the login closed after 3 hours without the late sudo", sink.incidents)
	}
}
