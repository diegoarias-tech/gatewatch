package ports

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

func recorded(t *testing.T) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{"tcp", "tcp6", "udp", "udp6"} {
		b, err := os.ReadFile(filepath.Join("testdata", "proc", "net", name))
		if err != nil {
			t.Fatal(err)
		}
		fsys["proc/net/"+name] = &fstest.MapFile{Data: b}
	}
	return fsys
}

func TestStepEmitsOnlyNewSockets(t *testing.T) {
	at := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	fsys := fstest.MapFS{
		"proc/net/tcp": {Data: []byte("header\n   0: 00000000:0016 00000000:0000 0A 0 0 0 0 0 1001\n")},
	}
	s := New(fsys, 0, func() time.Time { return at }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	seen, err := s.scan()
	if err != nil {
		t.Fatal(err)
	}

	full := recorded(t)
	for k, v := range full {
		fsys[k] = v
	}
	fsys["proc/412/comm"] = &fstest.MapFile{Data: []byte("nginx\n")}
	fsys["proc/412/fd/7"] = &fstest.MapFile{Data: []byte("socket:[1004]"), Mode: os.ModeSymlink}
	fsys["proc/self/fd/0"] = &fstest.MapFile{Data: []byte("/dev/null"), Mode: os.ModeSymlink}

	var got []event.Event
	s.step(seen, func(e event.Event) { got = append(got, e) })

	want := map[string]event.Event{
		"tcp 10.0.2.15:443":    {Port: 443, Proto: "tcp", Detail: "10.0.2.15", Process: "nginx"},
		"tcp :::22":            {Port: 22, Proto: "tcp", Detail: "::"},
		"tcp 2001:db8::1:8080": {Port: 8080, Proto: "tcp", Detail: "2001:db8::1"},
		"udp 0.0.0.0:68":       {Port: 68, Proto: "udp", Detail: "0.0.0.0"},
		"udp :::5353":          {Port: 5353, Proto: "udp", Detail: "::"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d events, want %d: %+v", len(got), len(want), got)
	}
	for _, e := range got {
		w, ok := want[e.Proto+" "+e.Detail+":"+strconv.Itoa(int(e.Port))]
		if !ok {
			t.Errorf("unexpected event %+v", e)
			continue
		}
		if e.Kind != event.KindPortOpen || e.Source != "ports" || !e.Time.Equal(at) || e.Process != w.Process {
			t.Errorf("event %+v, want process %q", e, w.Process)
		}
	}
}

func TestScanWithoutTablesFails(t *testing.T) {
	s := New(fstest.MapFS{}, 0, time.Now, slog.Default())
	if _, err := s.scan(); err == nil {
		t.Error("want an error when /proc/net is absent")
	}
}

func TestRun(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := New(fstest.MapFS{}, 0, time.Now, quiet).Run(context.Background(), func(event.Event) {}); err == nil {
		t.Error("want an error without socket tables")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := New(recorded(t), time.Millisecond, time.Now, quiet).Run(ctx, func(e event.Event) { t.Errorf("baseline emitted %+v", e) }); err != nil {
		t.Errorf("Run after cancel: %v", err)
	}
}
