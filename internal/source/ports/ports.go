// Package ports reports sockets that start listening on public addresses.
package ports

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/source"
)

var _ source.Source = (*Source)(nil)

// DefaultInterval is how often the socket tables are read.
const DefaultInterval = 30 * time.Second

var tables = []struct{ file, proto string }{
	{"proc/net/tcp", "tcp"},
	{"proc/net/tcp6", "tcp"},
	{"proc/net/udp", "udp"},
	{"proc/net/udp6", "udp"},
}

// Source polls the kernel's socket tables and emits event.KindPortOpen for each newly exposed socket.
type Source struct {
	fsys     fs.FS
	interval time.Duration
	now      func() time.Time
	log      *slog.Logger
}

// New returns a Source reading /proc from fsys, the host root in production.
func New(fsys fs.FS, interval time.Duration, now func() time.Time, log *slog.Logger) *Source {
	if interval <= 0 {
		interval = DefaultInterval
	}
	return &Source{fsys: fsys, interval: interval, now: now, log: log}
}

// Name implements source.Source.
func (s *Source) Name() string { return "ports" }

// Run implements source.Source.
func (s *Source) Run(ctx context.Context, emit func(event.Event)) error {
	seen, err := s.scan()
	if err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			seen = s.step(seen, emit)
		}
	}
}

// step reads the tables once, emits what is new since seen, and returns the new set.
func (s *Source) step(seen map[key]Socket, emit func(event.Event)) map[key]Socket {
	cur, err := s.scan()
	if err != nil {
		s.log.Warn("read socket tables", "err", err)
		return seen
	}
	fresh := make(map[uint64]bool)
	for k, sock := range cur {
		if _, ok := seen[k]; !ok {
			fresh[sock.Inode] = true
		}
	}
	names := processNames(s.fsys, fresh)
	for k, sock := range cur {
		if _, ok := seen[k]; ok {
			continue
		}
		emit(event.Event{
			Kind:    event.KindPortOpen,
			Time:    s.now(),
			Source:  s.Name(),
			Port:    sock.Addr.Port(),
			Proto:   sock.Proto,
			Process: names[sock.Inode],
			Detail:  sock.Addr.Addr().String(),
		})
	}
	return cur
}

type key struct {
	proto string
	addr  string
}

func (s *Source) scan() (map[key]Socket, error) {
	out := make(map[key]Socket)
	found := false
	for _, t := range tables {
		f, err := s.fsys.Open(t.file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", t.file, err)
		}
		socks, err := Parse(f, t.proto)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.file, err)
		}
		found = true
		for _, sock := range socks {
			out[key{sock.Proto, sock.Addr.String()}] = sock
		}
	}
	if !found {
		return nil, errors.New("no socket table under proc/net")
	}
	return out, nil
}
