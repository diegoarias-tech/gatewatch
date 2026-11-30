package pam

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

var now = time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func sshdEnv() map[string]string {
	return map[string]string{
		"PAM_TYPE": "open_session", "PAM_SERVICE": "sshd",
		"PAM_USER": "deploy", "PAM_RHOST": "203.0.113.7", "PAM_TTY": "ssh",
	}
}

func inboxFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestHookWritesOneRecord(t *testing.T) {
	dir := t.TempDir()
	if err := Hook(dir, env(sshdEnv()), now); err != nil {
		t.Fatal(err)
	}
	names := inboxFiles(t, dir)
	if len(names) != 1 || !strings.HasSuffix(names[0], ".json") {
		t.Fatalf("inbox = %q", names)
	}
	path := filepath.Join(dir, names[0])
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %o, want 600", fi.Mode().Perm())
	}
	b, _ := os.ReadFile(path)
	r, err := ParseRecord(b)
	if err != nil {
		t.Fatal(err)
	}
	want := Record{User: "deploy", RHost: "203.0.113.7", TTY: "ssh", Service: "sshd", Time: now}
	if r != want {
		t.Fatalf("record = %+v, want %+v", r, want)
	}
}

func TestHookIgnoresOtherEvents(t *testing.T) {
	tests := []struct {
		name string
		edit map[string]string
	}{
		{"close session", map[string]string{"PAM_TYPE": "close_session"}},
		{"auth", map[string]string{"PAM_TYPE": "auth"}},
		{"sudo", map[string]string{"PAM_SERVICE": "sudo"}},
		{"no type", map[string]string{"PAM_TYPE": ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := sshdEnv()
			for k, v := range tt.edit {
				e[k] = v
			}
			dir := t.TempDir()
			if err := Hook(dir, env(e), now); err != nil {
				t.Fatal(err)
			}
			if names := inboxFiles(t, dir); len(names) != 0 {
				t.Fatalf("wrote %q", names)
			}
		})
	}
}

func TestHookFailsFastWithoutInbox(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	start := time.Now()
	if err := Hook(dir, env(sshdEnv()), now); err == nil {
		t.Fatal("want an error")
	}
	if time.Since(start) > time.Second {
		t.Fatal("hook blocked")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the hook created the inbox")
	}
}

func TestDrainEmitsAndDeletes(t *testing.T) {
	dir := t.TempDir()
	for i, rhost := range []string{"203.0.113.7", "::ffff:198.51.100.2", "host.example"} {
		e := sshdEnv()
		e["PAM_RHOST"] = rhost
		if err := Hook(dir, env(e), now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "9-bad.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".partial.tmp"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []event.Event
	s := New(dir, nil)
	if err := s.Drain(func(e event.Event) { got = append(got, e) }); err != nil {
		t.Fatal(err)
	}
	want := []netip.AddrPort{
		netip.MustParseAddrPort("203.0.113.7:0"),
		netip.MustParseAddrPort("198.51.100.2:0"),
		{},
	}
	if len(got) != len(want) {
		t.Fatalf("emitted %d events, want %d", len(got), len(want))
	}
	for i, e := range got {
		if e.Kind != event.KindLogin || e.Source != "pam" || e.User != "deploy" || e.Service != "sshd" || e.TTY != "ssh" {
			t.Errorf("event %d = %+v", i, e)
		}
		if e.Remote != want[i] {
			t.Errorf("event %d remote = %v, want %v", i, e.Remote, want[i])
		}
		if !e.Time.Equal(now.Add(time.Duration(i) * time.Second)) {
			t.Errorf("event %d out of order: %v", i, e.Time)
		}
	}
	if names := inboxFiles(t, dir); len(names) != 1 || names[0] != ".partial.tmp" {
		t.Fatalf("inbox after drain = %q", names)
	}
}

func TestRunDrainsUntilCancelled(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pam")
	s := &Source{Inbox: dir, PollEvery: 5 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var got []event.Event
	done := make(chan error, 1)
	go func() {
		done <- s.Run(ctx, func(e event.Event) { mu.Lock(); got = append(got, e); mu.Unlock() })
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(dir); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Run never created the inbox")
		}
		time.Sleep(time.Millisecond)
	}
	if err := Hook(dir, env(sshdEnv()), now); err != nil {
		t.Fatal(err)
	}
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no event emitted")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestParseRecordRejects(t *testing.T) {
	tests := []string{
		``,
		`{`,
		`{"service":"sshd","time":"2026-11-29T18:00:00Z"}`,
		`{"user":"a","time":"2026-11-29T18:00:00Z"}`,
		`{"user":"a","service":"sshd"}`,
		`{"user":"a","service":"sshd","time":"yesterday"}`,
		`{"user":"` + strings.Repeat("a", maxRecord) + `","service":"sshd","time":"2026-11-29T18:00:00Z"}`,
	}
	for _, in := range tests {
		if _, err := ParseRecord([]byte(in)); err == nil {
			t.Errorf("ParseRecord(%.40q) accepted", in)
		}
	}
}

func FuzzParseRecord(f *testing.F) {
	f.Add([]byte(`{"user":"deploy","rhost":"203.0.113.7","tty":"ssh","service":"sshd","time":"2026-11-29T18:00:00Z"}`))
	f.Add([]byte(`{"user":"a","service":"b","time":"0001-01-01T00:00:00Z"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := ParseRecord(b)
		if err != nil {
			return
		}
		if r.User == "" || r.Service == "" {
			t.Fatalf("accepted %+v", r)
		}
		if e := r.Event(); e.Kind != event.KindLogin || e.Source != "pam" {
			t.Fatalf("event %+v", e)
		}
	})
}
