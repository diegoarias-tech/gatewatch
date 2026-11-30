package pam

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Source emits a KindLogin event for each record in its inbox, then deletes the record.
type Source struct {
	Inbox     string
	PollEvery time.Duration
	Log       *slog.Logger
}

// New returns a Source reading inbox every second.
func New(inbox string, log *slog.Logger) *Source {
	return &Source{Inbox: inbox, PollEvery: time.Second, Log: log}
}

// Name identifies the source in events and logs.
func (s *Source) Name() string { return "pam" }

// Run creates the inbox, then drains it until ctx ends.
func (s *Source) Run(ctx context.Context, emit func(event.Event)) error {
	if err := os.MkdirAll(s.Inbox, 0o700); err != nil {
		return fmt.Errorf("pam inbox: %w", err)
	}
	every := s.PollEvery
	if every <= 0 {
		every = time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.Drain(emit); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// Drain emits and deletes every complete record in the inbox, oldest first.
func (s *Source) Drain(emit func(event.Event)) error {
	entries, err := os.ReadDir(s.Inbox)
	if err != nil {
		return fmt.Errorf("pam inbox: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".json") && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(s.Inbox, name)
		r, err := readRecord(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			s.logger().Warn("dropping a malformed pam record", "file", name, "err", err)
		default:
			emit(r.Event())
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("pam inbox: %w", err)
		}
	}
	return nil
}

func (s *Source) logger() *slog.Logger {
	if s.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Log
}

func readRecord(path string) (Record, error) {
	f, err := os.Open(path) //nolint:gosec // G304: an entry the source listed in its own inbox
	if err != nil {
		return Record{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxRecord+1))
	if err != nil {
		return Record{}, fmt.Errorf("read %s: %w", path, err)
	}
	return ParseRecord(b)
}

// Event turns the record into the login event the pipeline expects.
func (r Record) Event() event.Event {
	e := event.Event{
		Kind:    event.KindLogin,
		Time:    r.Time,
		Source:  "pam",
		Service: r.Service,
		User:    r.User,
		TTY:     r.TTY,
	}
	if addr, err := netip.ParseAddr(r.RHost); err == nil {
		e.Remote = netip.AddrPortFrom(addr.Unmap(), 0)
	}
	return e
}
