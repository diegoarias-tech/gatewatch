package daemon

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

func TestLifecycleFoldsRestarts(t *testing.T) {
	dir := t.TempDir()
	host := event.Host{Name: "web-1"}
	at := time.Date(2026, 11, 30, 7, 0, 0, 0, time.UTC)
	announce := func(detail string, after time.Duration) event.Incident {
		t.Helper()
		l := loadLifecycle(dir)
		inc := l.announce(host, detail, at.Add(after))
		if err := l.save(dir); err != nil {
			t.Fatal(err)
		}
		return inc
	}
	details := func(inc event.Incident) []string {
		var out []string
		for _, e := range inc.Events {
			out = append(out, e.Detail)
		}
		return out
	}

	boot := announce(event.WatcherStarted, 0)
	stop := announce(event.WatcherStopped, 10*time.Hour)
	restart := announce(event.WatcherStarted, 10*time.Hour+5*time.Second)
	stop2 := announce(event.WatcherStopped, 10*time.Hour+40*time.Second)
	restart2 := announce(event.WatcherStarted, 10*time.Hour+44*time.Second)
	lateStop := announce(event.WatcherStopped, 10*time.Hour+44*time.Second+3*time.Minute)
	lateStart := announce(event.WatcherStarted, 10*time.Hour+44*time.Second+6*time.Minute)

	if boot.State != event.StateOpen || stop.State != event.StateOpen || stop.Key == boot.Key {
		t.Errorf("a stop after a long run joined the start's message: %s %s", boot.Key, stop.Key)
	}
	for _, inc := range []event.Incident{restart, stop2, restart2} {
		if inc.Key != stop.Key || inc.State != event.StateUpdated {
			t.Errorf("%v: key %s state %s, want the stop's message %s updated", details(inc), inc.Key, inc.State, stop.Key)
		}
	}
	want := []string{event.WatcherStopped, event.WatcherStarted, event.WatcherStopped, event.WatcherStarted}
	if got := details(restart2); !slices.Equal(got, want) {
		t.Errorf("run of restarts = %v, want %v", got, want)
	}
	if lateStop.Key == stop.Key || lateStop.State != event.StateOpen {
		t.Errorf("a stop 3 minutes after a restart joined it")
	}
	if lateStart.Key == lateStop.Key || lateStart.State != event.StateOpen {
		t.Errorf("a start 3 minutes after a stop joined it")
	}
}

func TestLifecycleStartsAfreshFromABadFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, lifecycleFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := loadLifecycle(dir)
	if inc := l.announce(event.Host{}, event.WatcherStarted, time.Now()); inc.State != event.StateOpen || len(inc.Events) != 1 {
		t.Errorf("a corrupt file was folded into: %+v", inc)
	}
}

func TestLifecycleRunIsBounded(t *testing.T) {
	var l lifecycle
	at := time.Date(2026, 11, 30, 7, 0, 0, 0, time.UTC)
	first := l.announce(event.Host{}, event.WatcherStopped, at)
	var inc event.Incident
	for i := range maxSteps {
		detail := event.WatcherStarted
		if i%2 == 1 {
			detail = event.WatcherStopped
		}
		at = at.Add(time.Second)
		inc = l.announce(event.Host{}, detail, at)
	}
	if inc.Key == first.Key || len(inc.Events) != 1 {
		t.Errorf("a run past %d steps kept growing: %d events", maxSteps, len(inc.Events))
	}
}

func TestRestartEditsTheStopMessage(t *testing.T) {
	n := newFakeNotifier()
	opts := testOptions(t)

	cancel, done := start(t, opts, testDeps(t, n))
	waitFor(t, n.seen, lifecycleIs(event.WatcherStarted))
	cancel()
	if err := finish(t, done); err != nil {
		t.Fatal(err)
	}
	stop := waitFor(t, n.seen, lifecycleIs(event.WatcherStopped))

	cancel, done = start(t, opts, testDeps(t, n))
	restart := waitFor(t, n.seen, func(inc event.Incident) bool { return inc.Key == stop.Key })
	if restart.State != event.StateUpdated || len(restart.Events) != 2 || restart.Events[1].Detail != event.WatcherStarted {
		t.Fatalf("restart = %s with %d events, want the stop's message updated with the start", restart.State, len(restart.Events))
	}
	cancel()
	if err := finish(t, done); err != nil {
		t.Fatal(err)
	}
	if again := waitFor(t, n.seen, func(inc event.Incident) bool { return inc.Key == stop.Key && len(inc.Events) == 3 }); again.Events[2].Detail != event.WatcherStopped {
		t.Errorf("a stop right after the restart did not join its message")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.opened) != 2 {
		t.Errorf("posted %d messages for start, stop, restart and stop, want 2", len(n.opened))
	}
}
