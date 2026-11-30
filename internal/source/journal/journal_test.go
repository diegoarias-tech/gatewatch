package journal

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

type fakeProcess struct {
	out  io.Reader
	exit error
}

func (p fakeProcess) Stdout() io.Reader { return p.out }
func (p fakeProcess) Wait() error       { return p.exit }

// fakeJournal plays back one recorded output per follow call and the previous boot's tail for -b -1.
type fakeJournal struct {
	mu       sync.Mutex
	follows  []string
	previous string
	calls    [][]string
	missing  bool
	noPrev   bool
	cancel   context.CancelFunc
}

func (f *fakeJournal) run(_ context.Context, args ...string) (Process, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
	if f.missing {
		return nil, ErrNoJournalctl
	}
	if slices.Contains(args, "-b") {
		if f.noPrev {
			return fakeProcess{out: strings.NewReader(""), exit: errors.New("no persistent journal")}, nil
		}
		return fakeProcess{out: strings.NewReader(f.previous)}, nil
	}
	if len(f.follows) == 0 {
		f.cancel()
		return fakeProcess{out: strings.NewReader(""), exit: errors.New("killed")}, nil
	}
	out := f.follows[0]
	f.follows = f.follows[1:]
	return fakeProcess{out: strings.NewReader(out), exit: errors.New("exit status 1")}, nil
}

func (f *fakeJournal) followCalls() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]string
	for _, c := range f.calls {
		if !slices.Contains(c, "-b") {
			out = append(out, c)
		}
	}
	return out
}

type harness struct {
	journal *fakeJournal
	waits   []time.Duration
	events  []event.Event
	dir     string
}

func newHarness(t *testing.T, bootID string, follows ...string) (*harness, *Source, context.Context) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	h := &harness{journal: &fakeJournal{follows: follows, cancel: cancel}, dir: t.TempDir()}
	src, err := New(Config{
		StateDir: h.dir,
		Run:      h.journal.run,
		BootID:   func() (string, error) { return bootID, nil },
		Now:      func() time.Time { return time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC) },
		Wait: func(_ context.Context, d time.Duration) error {
			h.waits = append(h.waits, d)
			return nil
		},
		Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return h, src, ctx
}

func (h *harness) emit(ev event.Event) { h.events = append(h.events, ev) }

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRunFirstRunSkipsHistory(t *testing.T) {
	h, src, ctx := newHarness(t, "boot-a", fixture(t, "debian12.jsonl"))
	if err := src.Run(ctx, h.emit); err != nil {
		t.Fatalf("Run: %v", err)
	}
	calls := h.journal.followCalls()
	if len(calls) < 2 {
		t.Fatalf("want a restart after exit, got %d calls", len(calls))
	}
	if !slices.Contains(calls[0], "--lines=0") {
		t.Errorf("first run without a cursor must pass --lines=0: %v", calls[0])
	}
	if slices.Contains(calls[1], "--lines=0") {
		t.Errorf("restart after reading entries must resume, not skip: %v", calls[1])
	}
	for _, id := range []string{"SYSLOG_IDENTIFIER=sshd", "SYSLOG_IDENTIFIER=sshd-session", "SYSLOG_IDENTIFIER=sshd-auth", "SYSLOG_IDENTIFIER=chage"} {
		if !slices.Contains(calls[0], id) {
			t.Errorf("missing match %s", id)
		}
	}
	if len(h.events) != 11 {
		t.Fatalf("got %d events, want 11", len(h.events))
	}
	if got := h.events[0]; got.Cursor == "" || got.Source != Name || got.PID != 812 {
		t.Errorf("first event lacks cursor, source or pid: %+v", got)
	}
}

func TestRunResumesFromCursorFile(t *testing.T) {
	h, src, ctx := newHarness(t, "boot-a", "")
	path := filepath.Join(h.dir, cursorFile)
	if err := os.WriteFile(path, []byte("s=1;i=9"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := src.Run(ctx, h.emit); err != nil {
		t.Fatalf("Run: %v", err)
	}
	first := h.journal.followCalls()[0]
	if slices.Contains(first, "--lines=0") {
		t.Errorf("existing cursor must not skip entries: %v", first)
	}
	if !slices.Contains(first, "--cursor-file="+path) {
		t.Errorf("missing cursor file argument: %v", first)
	}
}

func TestRunSavesCursorWhenJournalctlDiedBeforeWritingIt(t *testing.T) {
	h, src, ctx := newHarness(t, "boot-a", fixture(t, "arch.jsonl"), "")
	if err := src.Run(ctx, h.emit); err != nil {
		t.Fatalf("Run: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(h.dir, cursorFile))
	if err != nil {
		t.Fatalf("cursor file not written: %v", err)
	}
	if want := "s=8f2a;i=67;b=c41e;m=67;t=67;x=67"; string(b) != want {
		t.Errorf("cursor file = %q, want the last entry read %q", b, want)
	}
}

func TestRunAdvancesAStaleCursorFile(t *testing.T) {
	h, src, ctx := newHarness(t, "boot-a", fixture(t, "arch.jsonl"))
	path := filepath.Join(h.dir, cursorFile)
	if err := os.WriteFile(path, []byte("s=old;i=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := src.Run(ctx, h.emit); err != nil {
		t.Fatalf("Run: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "s=8f2a;i=67;b=c41e;m=67;t=67;x=67"; string(b) != want {
		t.Errorf("cursor file = %q, want the last entry read %q, so a restart replays nothing", b, want)
	}
}

func TestRunBackoff(t *testing.T) {
	h, src, ctx := newHarness(t, "boot-a", "", "", "", "", "", "", "", "", fixture(t, "debian13.jsonl"), "")
	if err := src.Run(ctx, h.emit); err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, 32 * time.Second, time.Minute, time.Minute,
		time.Second, 2 * time.Second,
	}
	if !slices.Equal(h.waits, want) {
		t.Errorf("waits = %v, want %v", h.waits, want)
	}
}

func TestRunMissingJournalctl(t *testing.T) {
	h, src, ctx := newHarness(t, "boot-a")
	h.journal.missing = true
	err := src.Run(ctx, h.emit)
	if !errors.Is(err, ErrNoJournalctl) {
		t.Fatalf("Run = %v, want ErrNoJournalctl", err)
	}
}

func TestRunBoot(t *testing.T) {
	tests := []struct {
		name     string
		stored   string
		previous string
		want     string
	}{
		{name: "volatile journal", stored: "boot-a", previous: "", want: event.BootUnknown},
		{name: "first start ever", stored: "", previous: "boot-clean.jsonl", want: ""},
		{name: "same boot", stored: "boot-b", previous: "boot-clean.jsonl", want: ""},
		{name: "clean reboot", stored: "boot-a", previous: "boot-clean.jsonl", want: event.BootClean},
		{name: "crash", stored: "boot-a", previous: "boot-unclean.jsonl", want: event.BootUnclean},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, src, ctx := newHarness(t, "boot-b")
			if tt.previous == "" {
				h.journal.noPrev = true
			} else {
				h.journal.previous = fixture(t, tt.previous)
			}
			if tt.stored != "" {
				if err := os.WriteFile(filepath.Join(h.dir, bootIDFile), []byte(tt.stored+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := src.Run(ctx, h.emit); err != nil {
				t.Fatalf("Run: %v", err)
			}
			var boots []event.Event
			for _, ev := range h.events {
				if ev.Kind == event.KindBoot {
					boots = append(boots, ev)
				}
			}
			switch {
			case tt.want == "" && len(boots) != 0:
				t.Errorf("unexpected boot event: %+v", boots)
			case tt.want != "" && (len(boots) != 1 || boots[0].Detail != tt.want):
				t.Errorf("boots = %+v, want one %q", boots, tt.want)
			}
			stored, err := os.ReadFile(filepath.Join(h.dir, bootIDFile))
			if err != nil || strings.TrimSpace(string(stored)) != "boot-b" {
				t.Errorf("stored boot id = %q, %v", stored, err)
			}
		})
	}
}

func TestNewRequiresStateDir(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("New without a state directory succeeded")
	}
}
