package spool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
)

type call struct {
	op      string
	key     string
	receipt notify.Receipt
}

type fakeNotifier struct {
	mu       sync.Mutex
	calls    []call
	failures int
	sent     chan struct{}
	next     int
	repost   bool
}

func newFakeNotifier(failures int) *fakeNotifier {
	return &fakeNotifier{failures: failures, sent: make(chan struct{}, 100)}
}

func (f *fakeNotifier) Name() string                 { return "fake" }
func (f *fakeNotifier) Verify(context.Context) error { return nil }

func (f *fakeNotifier) attempt() error {
	if f.failures > 0 {
		f.failures--
		return errors.New("slack is down")
	}
	return nil
}

func (f *fakeNotifier) Open(_ context.Context, inc event.Incident) (notify.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.attempt(); err != nil {
		return notify.Receipt{}, err
	}
	f.next++
	r := notify.Receipt{Channel: "C1", ID: fmt.Sprint(f.next)}
	f.calls = append(f.calls, call{op: "open", key: inc.Key, receipt: r})
	f.sent <- struct{}{}
	return r, nil
}

func (f *fakeNotifier) Update(_ context.Context, r notify.Receipt, inc event.Incident) (notify.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.attempt(); err != nil {
		return notify.Receipt{}, err
	}
	f.calls = append(f.calls, call{op: "update", key: inc.Key, receipt: r})
	f.sent <- struct{}{}
	if f.repost {
		f.next++
		return notify.Receipt{Channel: "C1", ID: fmt.Sprint(f.next)}, nil
	}
	return r, nil
}

func (f *fakeNotifier) Digest(context.Context, event.Digest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.attempt(); err != nil {
		return err
	}
	f.calls = append(f.calls, call{op: "digest"})
	f.sent <- struct{}{}
	return nil
}

func (f *fakeNotifier) snapshot() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

type waits struct {
	mu sync.Mutex
	ds []time.Duration
}

func (w *waits) wait(ctx context.Context, d time.Duration) error {
	w.mu.Lock()
	w.ds = append(w.ds, d)
	w.mu.Unlock()
	return ctx.Err()
}

func testOptions(w *waits) Options {
	return Options{
		MaxMessages: 10,
		Pace:        time.Second,
		MinBackoff:  time.Second,
		MaxBackoff:  8 * time.Second,
		Now:         func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
		Wait:        w.wait,
		Jitter:      func(time.Duration) time.Duration { return 0 },
	}
}

func incident(key string, state event.State, sev event.Severity) Message {
	return IncidentMessage(event.Incident{Key: key, State: state, Severity: sev})
}

func mustOpen(t *testing.T, dir string, n notify.Notifier, opts Options) *Spool {
	t.Helper()
	s, err := Open(dir, n, opts)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustEnqueue(t *testing.T, s *Spool, msgs ...Message) {
	t.Helper()
	for _, m := range msgs {
		if err := s.Enqueue(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
}

func runUntil(t *testing.T, s *Spool, n *fakeNotifier, deliveries int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	for range deliveries {
		select {
		case <-n.sent:
		case <-time.After(5 * time.Second):
			t.Fatal("delivery did not happen")
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDeliversInOrderAndUpdatesTheSameMessage(t *testing.T) {
	dir := t.TempDir()
	n := newFakeNotifier(0)
	s := mustOpen(t, dir, n, testOptions(&waits{}))
	mustEnqueue(t, s,
		incident("login/a", event.StateOpen, event.High),
		DigestMessage(event.Digest{Total: 3}),
		incident("login/a", event.StateUpdated, event.Critical),
	)
	runUntil(t, s, n, 3)
	got := n.snapshot()
	want := []call{{op: "open", key: "login/a", receipt: notify.Receipt{Channel: "C1", ID: "1"}}, {op: "digest"}, {op: "update", key: "login/a", receipt: notify.Receipt{Channel: "C1", ID: "1"}}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("calls %v, want %v", got, want)
	}
	if s.Len() != 0 {
		t.Fatalf("%d messages left", s.Len())
	}
}

func TestReceiptSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	first := newFakeNotifier(0)
	s := mustOpen(t, dir, first, testOptions(&waits{}))
	mustEnqueue(t, s, incident("login/a", event.StateOpen, event.High))
	runUntil(t, s, first, 1)

	second := newFakeNotifier(0)
	s = mustOpen(t, dir, second, testOptions(&waits{}))
	mustEnqueue(t, s, incident("login/a", event.StateUpdated, event.High))
	runUntil(t, s, second, 1)
	got := second.snapshot()
	if len(got) != 1 || got[0].op != "update" || got[0].receipt.ID != "1" {
		t.Fatalf("after restart got %v, want an update of message 1", got)
	}
}

func TestUpdateKeepsTheReceiptOfARepostedMessage(t *testing.T) {
	dir := t.TempDir()
	first := newFakeNotifier(0)
	first.repost = true
	s := mustOpen(t, dir, first, testOptions(&waits{}))
	mustEnqueue(t, s, incident("login/a", event.StateOpen, event.High), incident("login/a", event.StateUpdated, event.High))
	runUntil(t, s, first, 2)

	second := newFakeNotifier(0)
	s = mustOpen(t, dir, second, testOptions(&waits{}))
	mustEnqueue(t, s, incident("login/a", event.StateClosed, event.High))
	runUntil(t, s, second, 1)
	if got := second.snapshot(); len(got) != 1 || got[0].receipt.ID != "2" {
		t.Fatalf("after a repost got %v, want an update of message 2", got)
	}
}

func TestReopenMidStreamLosesNothingAndSendsNothingTwice(t *testing.T) {
	dir := t.TempDir()
	first := newFakeNotifier(0)
	s := mustOpen(t, dir, first, testOptions(&waits{}))
	for i := range 6 {
		mustEnqueue(t, s, incident(fmt.Sprintf("k%d", i), event.StateOpen, event.High))
	}
	runUntil(t, s, first, 2)

	second := newFakeNotifier(0)
	s = mustOpen(t, dir, second, testOptions(&waits{}))
	if s.Len()+len(first.snapshot()) != 6 {
		t.Fatalf("lost messages: %d queued, %d sent", s.Len(), len(first.snapshot()))
	}
	runUntil(t, s, second, s.Len())
	seen := map[string]int{}
	for _, c := range append(first.snapshot(), second.snapshot()...) {
		seen[c.key]++
	}
	for i := range 6 {
		if k := fmt.Sprintf("k%d", i); seen[k] != 1 {
			t.Fatalf("%s sent %d times", k, seen[k])
		}
	}
}

func TestSequenceIsMonotonicAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	n := newFakeNotifier(0)
	s := mustOpen(t, dir, n, testOptions(&waits{}))
	mustEnqueue(t, s, incident("a", event.StateOpen, event.High))
	runUntil(t, s, n, 1)
	s = mustOpen(t, dir, n, testOptions(&waits{}))
	mustEnqueue(t, s, incident("b", event.StateOpen, event.High))
	m, err := s.load(2)
	if err != nil || m.Seq != 2 {
		t.Fatalf("second message seq %d err %v, want 2", m.Seq, err)
	}
}

func TestBackoffGrowsAndCaps(t *testing.T) {
	w := &waits{}
	n := newFakeNotifier(5)
	s := mustOpen(t, t.TempDir(), n, testOptions(w))
	mustEnqueue(t, s, incident("a", event.StateOpen, event.High))
	runUntil(t, s, n, 1)
	w.mu.Lock()
	defer w.mu.Unlock()
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second}
	if fmt.Sprint(w.ds[:5]) != fmt.Sprint(want) {
		t.Fatalf("waits %v, want %v first", w.ds, want)
	}
}

func TestFullSpoolDropsOldestInfoFirst(t *testing.T) {
	opts := testOptions(&waits{})
	opts.MaxMessages = 3
	n := newFakeNotifier(0)
	s := mustOpen(t, t.TempDir(), n, opts)
	mustEnqueue(t, s,
		incident("high-1", event.StateOpen, event.High),
		DigestMessage(event.Digest{Total: 1}),
		incident("info-1", event.StateOpen, event.Info),
		incident("high-2", event.StateOpen, event.Critical),
		incident("high-3", event.StateOpen, event.High),
	)
	if s.Dropped() != 2 {
		t.Fatalf("dropped %d, want 2", s.Dropped())
	}
	runUntil(t, s, n, 3)
	var keys []string
	for _, c := range n.snapshot() {
		keys = append(keys, c.key)
	}
	if fmt.Sprint(keys) != "[high-1 high-2 high-3]" {
		t.Fatalf("sent %v", keys)
	}
}

func TestFullSpoolWithoutInfoDropsOldest(t *testing.T) {
	opts := testOptions(&waits{})
	opts.MaxMessages = 1
	s := mustOpen(t, t.TempDir(), newFakeNotifier(0), opts)
	mustEnqueue(t, s, incident("a", event.StateOpen, event.High), incident("b", event.StateOpen, event.High))
	if m, err := s.load(2); s.Len() != 1 || s.Dropped() != 1 || err != nil || m.Incident.Key != "b" {
		t.Fatalf("len %d dropped %d err %v", s.Len(), s.Dropped(), err)
	}
}

func TestEnqueueRejectsInvalidMessages(t *testing.T) {
	s := mustOpen(t, t.TempDir(), newFakeNotifier(0), testOptions(&waits{}))
	tests := []struct {
		name string
		msg  Message
	}{
		{name: "empty", msg: Message{}},
		{name: "both", msg: Message{Incident: &event.Incident{}, Digest: &event.Digest{}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := s.Enqueue(context.Background(), tt.msg); err == nil {
				t.Fatal("want an error")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Enqueue(ctx, DigestMessage(event.Digest{})); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
}

func TestOpenRejectsCorruptState(t *testing.T) {
	dir := t.TempDir()
	if err := writeAtomic(dir, msgName(1), "not a message"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, newFakeNotifier(0), testOptions(&waits{})); err == nil {
		t.Fatal("want an error for a corrupt message")
	}
}

func TestOpenRemovesLeftoverTempFiles(t *testing.T) {
	dir := t.TempDir()
	leftover := filepath.Join(dir, ".msg-1.json.tmp-123")
	if err := os.WriteFile(leftover, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := mustOpen(t, dir, newFakeNotifier(0), testOptions(&waits{}))
	if _, err := os.Stat(leftover); !errors.Is(err, os.ErrNotExist) || s.Len() != 0 {
		t.Fatalf("leftover kept: %v, len %d", err, s.Len())
	}
}

func TestFlushWaitsForDeliveryAndReportsEachSend(t *testing.T) {
	n := newFakeNotifier(1)
	var mu sync.Mutex
	var sent []uint64
	opts := testOptions(&waits{})
	opts.Sent = func(m Message) {
		mu.Lock()
		sent = append(sent, m.Seq)
		mu.Unlock()
	}
	s := mustOpen(t, t.TempDir(), n, opts)
	if err := s.Flush(context.Background()); err != nil {
		t.Fatalf("Flush on an empty spool = %v", err)
	}
	mustEnqueue(t, s, incident("login/a", event.StateOpen, event.High), DigestMessage(event.Digest{Total: 1}))

	short, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := s.Flush(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Flush without Run = %v, want the deadline", err)
	}

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	flushCtx, cancelFlush := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelFlush()
	if err := s.Flush(flushCtx); err != nil {
		t.Fatalf("Flush = %v", err)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(sent, []uint64{1, 2}) {
		t.Errorf("sent = %v, want [1 2]", sent)
	}
}
