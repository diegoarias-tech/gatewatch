package state

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

var t0 = time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)

func open(t *testing.T, dir string, opts Options) *Store {
	t.Helper()
	if opts.Now == nil {
		opts.Now = func() time.Time { return t0 }
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.FlushDelay == 0 {
		opts.FlushDelay = time.Hour
	}
	s, err := Open(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func login(user, addr string, asn uint32, cc, key string) Login {
	return Login{User: user, Addr: netip.MustParseAddr(addr), Geo: event.Geo{ASN: asn, CountryCode: cc}, Fingerprint: key, Time: t0}
}

func TestQueries(t *testing.T) {
	s := open(t, t.TempDir(), Options{})
	s.Record(login("diego", "81.2.69.160", 20712, "GB", "SHA256:abc"))

	tests := []struct {
		name string
		got  bool
		want bool
	}{
		{"seen address", s.FirstFromAddress("diego", netip.MustParseAddr("81.2.69.160")), false},
		{"mapped form of a seen address", s.FirstFromAddress("diego", netip.MustParseAddr("::ffff:81.2.69.160")), false},
		{"new address", s.FirstFromAddress("diego", netip.MustParseAddr("81.2.69.161")), true},
		{"same address other user", s.FirstFromAddress("root", netip.MustParseAddr("81.2.69.160")), true},
		{"seen network", s.FirstFromNetwork("diego", 20712), false},
		{"new network", s.FirstFromNetwork("diego", 13335), true},
		{"unknown network is never first", s.FirstFromNetwork("diego", 0), false},
		{"seen country", s.FirstFromCountry("diego", "GB"), false},
		{"new country", s.FirstFromCountry("diego", "SE"), true},
		{"unknown country is never first", s.FirstFromCountry("diego", ""), false},
		{"known key", s.KnownKey("diego", "SHA256:abc"), true},
		{"unknown key", s.KnownKey("diego", "SHA256:xyz"), false},
		{"empty key is never known", s.KnownKey("diego", ""), false},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, tt.got, tt.want)
		}
	}
}

func TestPersistsAcrossOpen(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, Options{})
	s.Record(login("diego", "81.2.69.160", 20712, "GB", "SHA256:abc"))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	r := open(t, dir, Options{})
	if r.FirstFromAddress("diego", netip.MustParseAddr("81.2.69.160")) || !r.KnownKey("diego", "SHA256:abc") {
		t.Fatal("history did not survive a reopen")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("state dir holds %d files, want only %s", len(entries), FileName)
	}
}

func TestFirstAndLastSeen(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, Options{})
	l := login("diego", "81.2.69.160", 0, "", "")
	s.Record(l)
	l.Time = t0.Add(time.Hour)
	s.Record(l)
	l.Time = t0.Add(-time.Hour)
	s.Record(l)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	var doc document
	data, _ := os.ReadFile(filepath.Join(dir, FileName))
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	got := doc.Users["diego"].Addresses["81.2.69.160"]
	if !got.First.Equal(t0) || !got.Last.Equal(t0.Add(time.Hour)) {
		t.Fatalf("seen = %+v", got)
	}
	if doc.Version != schemaVersion {
		t.Fatalf("version = %d", doc.Version)
	}
}

func TestBoundedPerUser(t *testing.T) {
	s := open(t, t.TempDir(), Options{MaxPerUser: 3})
	for i := range 5 {
		l := login("diego", fmt.Sprintf("81.2.69.%d", i), 0, "", "")
		l.Time = t0.Add(time.Duration(i) * time.Minute)
		s.Record(l)
	}
	for i, wantFirst := range []bool{true, true, false, false, false} {
		addr := netip.MustParseAddr(fmt.Sprintf("81.2.69.%d", i))
		if got := s.FirstFromAddress("diego", addr); got != wantFirst {
			t.Errorf("FirstFromAddress(%s) = %v, want %v", addr, got, wantFirst)
		}
	}
}

func TestCoalescedWrites(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, Options{FlushDelay: 50 * time.Millisecond})
	for i := range 100 {
		s.Record(login("diego", fmt.Sprintf("81.2.69.%d", i), 0, "", ""))
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err == nil {
		t.Fatal("a burst rewrote the file before the flush delay")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, FileName)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("coalesced write never happened")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentUse(t *testing.T) {
	s := open(t, t.TempDir(), Options{FlushDelay: time.Millisecond})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 50 {
				addr := fmt.Sprintf("81.2.%d.%d", i, j)
				s.Record(login("diego", addr, uint32(i+1), "GB", ""))
				_ = s.FirstFromAddress("diego", netip.MustParseAddr(addr))
				_ = s.Flush()
			}
		})
	}
	wg.Wait()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCorruptFileMovedAside(t *testing.T) {
	for name, body := range map[string]string{
		"not json":       "{nope",
		"future version": `{"version": 99, "users": {}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, FileName)
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			s := open(t, dir, Options{Logger: slog.New(slog.NewTextHandler(&logs, nil))})
			if !s.FirstFromAddress("diego", netip.MustParseAddr("81.2.69.160")) {
				t.Fatal("fresh store remembers an address")
			}
			aside := path + ".corrupt-20261129T180000Z"
			if got, err := os.ReadFile(aside); err != nil || string(got) != body {
				t.Fatalf("corrupt file not kept at %s: %v", aside, err)
			}
			if !strings.Contains(logs.String(), "level=WARN") {
				t.Fatalf("no warning logged: %s", logs.String())
			}
		})
	}
}

func TestOpenFailsOnUnreadableDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FileName)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(filepath.Dir(dir), Options{}); err == nil {
		t.Fatal("Open read a directory as the history file")
	}
}

func FuzzLoad(f *testing.F) {
	f.Add([]byte(`{"version":1,"users":{"d":{"addresses":{"1.2.3.4":{"first":"2026-01-01T00:00:00Z","last":"2026-01-01T00:00:00Z"}}}}}`))
	f.Add([]byte(`{"version":1,"users":{"d":null}}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, FileName), data, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Open(dir, Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatal(err)
		}
		s.Record(login("d", "1.2.3.4", 1, "GB", "k"))
		_ = s.FirstFromCountry("d", "GB")
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	})
}
