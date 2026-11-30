package rules

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

func updateChange(at time.Time, p string) event.Event {
	return event.Event{
		Kind: event.KindFileChange, Time: at, Source: "files", Path: p, Change: event.ChangeModified,
		Updater: "dpkg", Packages: "libpam-runtime 1.5.3-5ubuntu5.7",
	}
}

var pamFiles = []string{"/etc/pam.d/common-auth", "/etc/pam.d/common-password", "/etc/pam.d/common-session"}

func TestPackageUpdateIsOneMediumIncident(t *testing.T) {
	e, sink, c := newTestEngine(&fakeEnricher{})
	for _, p := range pamFiles {
		mustHandle(t, e, updateChange(c.Now(), p))
	}
	settle(t, e, c)
	if len(sink.incidents) != 0 {
		t.Fatalf("an update's file changes alerted at once: %+v", severities(sink.incidents))
	}

	c.Advance(10 * time.Minute)
	mustTick(t, e)
	if len(sink.incidents) != 1 {
		t.Fatalf("want one update incident, got %d", len(sink.incidents))
	}
	inc := sink.incidents[0]
	if inc.Severity != event.Medium || inc.State != event.StateOpen || inc.Context.Updater != "dpkg" {
		t.Errorf("incident = %s %s updater %q, want medium open dpkg", inc.Severity, inc.State, inc.Context.Updater)
	}
	if len(inc.Events) != len(pamFiles) {
		t.Errorf("events = %d, want %d", len(inc.Events), len(pamFiles))
	}
	if !slices.Equal(inc.Context.Reasons, []string{ReasonPackageUpdate("dpkg")}) {
		t.Errorf("reasons = %q", inc.Context.Reasons)
	}
}

func TestPackageUpdateGrowsInPlace(t *testing.T) {
	e, sink, c := newTestEngine(&fakeEnricher{})
	c.Advance(9 * time.Minute)
	mustHandle(t, e, updateChange(c.Now(), pamFiles[0]))
	settle(t, e, c)
	c.Advance(time.Minute)
	mustTick(t, e)

	c.Advance(2 * time.Minute)
	mustHandle(t, e, updateChange(c.Now(), "/etc/ssh/sshd_config"))
	settle(t, e, c)
	c.Advance(10 * time.Minute)
	mustTick(t, e)

	if len(sink.incidents) != 2 {
		t.Fatalf("want the update sent then edited, got %d sends", len(sink.incidents))
	}
	first, second := sink.incidents[0], sink.incidents[1]
	if second.Key != first.Key || second.State != event.StateUpdated || len(second.Events) != 2 {
		t.Errorf("second send = %s %s with %d events, want %s updated with 2", second.Key, second.State, len(second.Events), first.Key)
	}

	c.Advance(10 * time.Minute)
	mustTick(t, e)
	if len(sink.incidents) != 2 {
		t.Errorf("an unchanged update was sent again")
	}
}

func TestPackageUpdateAfterAGapIsANewIncident(t *testing.T) {
	e, sink, c := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, updateChange(c.Now(), pamFiles[0]))
	settle(t, e, c)
	c.Advance(updateGap + time.Minute)
	mustHandle(t, e, updateChange(c.Now(), pamFiles[1]))
	settle(t, e, c)
	c.Advance(10 * time.Minute)
	mustTick(t, e)

	if len(sink.incidents) != 2 || sink.incidents[0].Key == sink.incidents[1].Key {
		t.Fatalf("want two update incidents with their own keys, got %d", len(sink.incidents))
	}
	for _, inc := range sink.incidents {
		if inc.State != event.StateOpen || len(inc.Events) != 1 {
			t.Errorf("%s: %s with %d events, want open with 1", inc.Key, inc.State, len(inc.Events))
		}
	}
}

func TestPackageUpdateKeepsKeyAndCriticalAlerts(t *testing.T) {
	tests := []struct {
		name string
		ev   func(time.Time) event.Event
		want event.Severity
	}{
		{"key added", func(at time.Time) event.Event {
			ev := updateChange(at, "/root/.ssh/authorized_keys")
			ev.Detail = "added 1 key"
			return ev
		}, event.Critical},
		{"key removed", func(at time.Time) event.Event {
			ev := updateChange(at, "/root/.ssh/authorized_keys")
			ev.Detail = "removed 1 key"
			return ev
		}, event.High},
		{"preload", func(at time.Time) event.Event { return updateChange(at, "/etc/ld.so.preload") }, event.Critical},
		{"no package manager", func(at time.Time) event.Event {
			ev := updateChange(at, pamFiles[0])
			ev.Updater, ev.Packages = "", ""
			return ev
		}, event.High},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sink, c := newTestEngine(&fakeEnricher{})
			mustHandle(t, e, tt.ev(c.Now()))
			settle(t, e, c)
			if got := severities(sink.incidents); !slices.Equal(got, []event.Severity{tt.want}) {
				t.Fatalf("sent %v at once, want [%s]", got, tt.want)
			}
		})
	}
}

func TestDrainSendsTheMediumBatchAndTheUpdate(t *testing.T) {
	e, sink, c := newTestEngine(&fakeEnricher{})
	mustHandle(t, e, event.Event{Kind: event.KindPortOpen, Time: c.Now(), Port: 8080, Proto: "tcp"})
	mustHandle(t, e, updateChange(c.Now(), pamFiles[0]))
	if err := e.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := severities(sink.incidents); !slices.Equal(got, []event.Severity{event.Medium, event.Medium}) {
		t.Fatalf("drain sent %v, want the port and the update", got)
	}
}
