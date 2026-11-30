package daemon

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
	"github.com/diegoarias-tech/gatewatch/internal/source"
	"github.com/diegoarias-tech/gatewatch/internal/source/journal"
	"github.com/diegoarias-tech/gatewatch/internal/spool"
)

type fakeNotifier struct {
	mu     sync.Mutex
	opened []event.Incident
	seen   chan event.Incident
}

func newFakeNotifier() *fakeNotifier { return &fakeNotifier{seen: make(chan event.Incident, 64)} }

func (f *fakeNotifier) Name() string                 { return "fake" }
func (f *fakeNotifier) Verify(context.Context) error { return nil }
func (f *fakeNotifier) Digest(context.Context, event.Digest) error {
	return nil
}

func (f *fakeNotifier) Open(_ context.Context, inc event.Incident) (notify.Receipt, error) {
	f.mu.Lock()
	f.opened = append(f.opened, inc)
	id := strconv.Itoa(len(f.opened))
	f.mu.Unlock()
	f.seen <- inc
	return notify.Receipt{Channel: "C1", ID: id}, nil
}

func (f *fakeNotifier) Update(_ context.Context, r notify.Receipt, inc event.Incident) (notify.Receipt, error) {
	f.seen <- inc
	return r, nil
}

type fakeSource struct {
	name   string
	events chan event.Event
	fail   int32
	err    error
	runs   atomic.Int32
}

func (s *fakeSource) Name() string { return s.name }

func (s *fakeSource) Run(ctx context.Context, emit func(event.Event)) error {
	if n := s.runs.Add(1); n <= s.fail {
		return s.err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-s.events:
			emit(ev)
		}
	}
}

type noGeo struct{}

func (noGeo) Lookup(netip.Addr) event.Geo { return event.Geo{} }

func testDeps(t *testing.T, n notify.Notifier, srcs ...source.Source) deps {
	t.Helper()
	return deps{
		now:      time.Now,
		load:     func(string) (config.Config, error) { return config.Default(), nil },
		notifier: func(config.Config, *slog.Logger) (notify.Notifier, error) { return n, nil },
		sources: func(config.Config, string, string, *slog.Logger) ([]source.Source, error) {
			return srcs, nil
		},
		geo: func(config.Config, *slog.Logger) (geoLookup, func() error) {
			return noGeo{}, func() error { return nil }
		},
		hostFS:       fstest.MapFS{"etc/ssh/sshd_config": {Data: []byte("PasswordAuthentication no\nKbdInteractiveAuthentication no\n")}},
		readFile:     func(string) ([]byte, error) { return []byte("PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\n"), nil },
		hostname:     func() (string, error) { return "web-1", nil },
		wait:         sleep,
		backoff:      backoff{min: time.Millisecond, max: 4 * time.Millisecond},
		tickEvery:    time.Hour,
		statusEvery:  time.Hour,
		policyEvery:  time.Hour,
		flushTimeout: 2 * time.Second,
		spool:        spool.Options{Pace: time.Millisecond, MinBackoff: time.Millisecond, MaxBackoff: 10 * time.Millisecond},
	}
}

func testOptions(t *testing.T) Options {
	t.Helper()
	return Options{
		ConfigPath: "unused.toml",
		StateDir:   t.TempDir(),
		RuntimeDir: t.TempDir(),
		Version:    "1.2.3",
		Logger:     slog.New(slog.DiscardHandler),
	}
}

type result struct{ err error }

func start(t *testing.T, opts Options, d deps) (stop context.CancelFunc, done <-chan result) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	results := make(chan result, 1)
	go func() { results <- result{run(ctx, opts, d)} }()
	t.Cleanup(cancel)
	return cancel, results
}

func waitFor(t *testing.T, seen <-chan event.Incident, match func(event.Incident) bool) event.Incident {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case inc := <-seen:
			if match(inc) {
				return inc
			}
		case <-timeout:
			t.Fatal("timed out waiting for an incident")
		}
	}
}

func lifecycleIs(detail string) func(event.Incident) bool {
	return func(inc event.Incident) bool {
		return len(inc.Events) > 0 && inc.Events[0].Kind == event.KindWatcher && inc.Events[0].Detail == detail
	}
}

func finish(t *testing.T, done <-chan result) error {
	t.Helper()
	select {
	case r := <-done:
		return r.err
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
		return nil
	}
}

func TestLoginReachesNotifier(t *testing.T) {
	n := newFakeNotifier()
	src := &fakeSource{name: "journal", events: make(chan event.Event, 1)}
	cancel, done := start(t, testOptions(t), testDeps(t, n, src))

	started := waitFor(t, n.seen, lifecycleIs(event.WatcherStarted))
	if started.Host.Name != "web-1" || started.Host.OS != "Debian GNU/Linux 13 (trixie)" || started.Host.Version != "1.2.3" {
		t.Errorf("host = %+v", started.Host)
	}

	src.events <- event.Event{
		Kind:    event.KindLogin,
		Time:    time.Now(),
		Source:  "journal",
		Service: "sshd",
		User:    "alice",
		Remote:  netip.MustParseAddrPort("203.0.113.7:50022"),
		Method:  "publickey",
	}
	login := waitFor(t, n.seen, func(inc event.Incident) bool {
		return len(inc.Events) > 0 && inc.Events[0].Kind == event.KindLogin
	})
	if login.State != event.StateOpen {
		t.Errorf("state = %s, want open", login.State)
	}
	if login.Events[0].User != "alice" {
		t.Errorf("user = %q", login.Events[0].User)
	}

	cancel()
	if err := finish(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestCancelAnnouncesStop(t *testing.T) {
	n := newFakeNotifier()
	cancel, done := start(t, testOptions(t), testDeps(t, n))
	waitFor(t, n.seen, lifecycleIs(event.WatcherStarted))

	cancel()
	if err := finish(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, n.seen, lifecycleIs(event.WatcherStopped))
}

func TestStatusWrittenAndRead(t *testing.T) {
	opts := testOptions(t)
	n := newFakeNotifier()
	before := time.Now()
	cancel, done := start(t, opts, testDeps(t, n))
	waitFor(t, n.seen, lifecycleIs(event.WatcherStarted))
	cancel()
	if err := finish(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}

	st, err := ReadStatus(opts.StateDir)
	if err != nil {
		t.Fatalf("ReadStatus: %v", err)
	}
	if st.Version != "1.2.3" {
		t.Errorf("version = %q", st.Version)
	}
	if st.Started.Before(before.Add(-time.Second)) || st.LastSent.IsZero() {
		t.Errorf("status = %+v", st)
	}
	if st.Pending != 0 || st.Dropped != 0 {
		t.Errorf("pending %d dropped %d, want 0 and 0", st.Pending, st.Dropped)
	}
}

func TestFailingSourceRestarts(t *testing.T) {
	n := newFakeNotifier()
	src := &fakeSource{name: "ports", events: make(chan event.Event), fail: 3, err: errors.New("proc unreadable")}
	cancel, done := start(t, testOptions(t), testDeps(t, n, src))

	deadline := time.Now().Add(5 * time.Second)
	for src.runs.Load() <= src.fail {
		if time.Now().After(deadline) {
			t.Fatalf("source ran %d times, want more than %d", src.runs.Load(), src.fail)
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := finish(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestMissingJournalctlIsFatal(t *testing.T) {
	n := newFakeNotifier()
	src := &fakeSource{name: "journal", fail: 1, err: journal.ErrNoJournalctl}
	_, done := start(t, testOptions(t), testDeps(t, n, src))

	err := finish(t, done)
	if !errors.Is(err, journal.ErrNoJournalctl) {
		t.Fatalf("Run = %v, want ErrNoJournalctl", err)
	}
	waitFor(t, n.seen, lifecycleIs(event.WatcherStopped))
}

func TestReloadAnnouncesConfigChange(t *testing.T) {
	n := newFakeNotifier()
	hup := make(chan os.Signal, 1)
	opts := testOptions(t)
	opts.Reload = hup
	cancel, done := start(t, opts, testDeps(t, n))
	waitFor(t, n.seen, lifecycleIs(event.WatcherStarted))

	hup <- os.Interrupt
	waitFor(t, n.seen, lifecycleIs(event.WatcherConfigChanged))

	cancel()
	if err := finish(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestReloadFailureKeepsRunning(t *testing.T) {
	n := newFakeNotifier()
	hup := make(chan os.Signal, 1)
	opts := testOptions(t)
	opts.Reload = hup
	d := testDeps(t, n)
	var loads atomic.Int32
	d.load = func(string) (config.Config, error) {
		if loads.Add(1) > 1 {
			return config.Config{}, errors.New("bad toml")
		}
		return config.Default(), nil
	}
	cancel, done := start(t, opts, d)
	waitFor(t, n.seen, lifecycleIs(event.WatcherStarted))

	hup <- os.Interrupt
	for loads.Load() < 2 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := finish(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, inc := range n.opened {
		if lifecycleIs(event.WatcherConfigChanged)(inc) {
			t.Fatal("a failed reload announced a configuration change")
		}
	}
}

func TestLoginsOffDropsPAMLogins(t *testing.T) {
	w := config.Watch{Logins: false, PAM: true}
	if wanted(w, event.KindLogin) {
		t.Error("a PAM-hook login passed with logins off")
	}
	w.Logins = true
	if !wanted(w, event.KindLogin) {
		t.Error("a login was dropped with logins on")
	}
}
